package sso

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/oauth2-proxy/mockoidc"
)

const (
	redirect = "https://c8.acme.com/auth/callback"
	secret   = "the-client-secret"
	access   = "the-access-token"
	gitHubID = "https://github.com/login/oauth"
	entraID  = "https://login.microsoftonline.com/11112222-bbbb-3333-cccc-4444dddd5555/v2.0"
)

type object = map[string]any

// standIn is a provider at its real address. It is as strict as the real one: a scope that it does not know ends the sign-in.
type standIn struct {
	issuer string
	// scopes are the ones it knows; silent keeps them out of its description.
	scopes []string
	silent bool
	// token and info are the claims of the ID token and of the user info address; without info there is no such address.
	token, info object
	// described is added to its description.
	described object
	// api has the answers of its other addresses, by the address without the query. A list answers one page after the other.
	api map[string][]object
	// teams is the answer of GitHub, which is a list.
	teams []object
}

// world stands in for the internet with one provider in it. It gives the access token to nobody but the addresses in it.
type world struct {
	standIn
	t   *testing.T
	key *mockoidc.Keypair
	// challenge and nonce are what the sign-in began with.
	challenge, nonce string
	calls            map[string]int
	asked            []url.Values
}

func (w *world) sign(k *rsa.PrivateKey, claims object) string {
	kid, err := w.key.KeyID()
	if err != nil {
		w.t.Fatal(err)
	}
	body, _ := json.Marshal(claims)
	b64 := base64.RawURLEncoding.EncodeToString
	in := b64([]byte(`{"alg":"RS256","typ":"JWT","kid":"`+kid+`"}`)) + "." + b64(body)
	sum := sha256.Sum256([]byte(in))
	sig, err := rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA256, sum[:])
	if err != nil {
		w.t.Fatal(err)
	}
	return in + "." + b64(sig)
}

// idToken is what the provider says about Ada, with some claims replaced.
func (w *world) idToken(k *rsa.PrivateKey) string {
	c := object{"iss": w.issuer, "aud": "control8", "sub": "ada-1", "nonce": w.nonce, "iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix()}
	maps.Copy(c, w.token)
	return w.sign(k, c)
}

func answer(status int, body any) *http.Response {
	raw, isText := body.(string)
	if !isText {
		b, _ := json.Marshal(body)
		raw = string(b)
	}
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(raw))}
}

// RoundTrip answers for the provider.
func (w *world) RoundTrip(r *http.Request) (*http.Response, error) {
	at := r.URL.Scheme + "://" + r.URL.Host + r.URL.Path
	home := strings.TrimSuffix(w.issuer, "/")
	switch at {
	case home + "/.well-known/openid-configuration":
		about := object{"issuer": w.issuer, "authorization_endpoint": home + "/authorize", "token_endpoint": home + "/token", "jwks_uri": home + "/keys",
			"id_token_signing_alg_values_supported": []string{"RS256"}}
		if !w.silent {
			about["scopes_supported"] = w.scopes
		}
		if w.info != nil {
			about["userinfo_endpoint"] = home + "/userinfo"
		}
		maps.Copy(about, w.described)
		return answer(200, about), nil
	case home + "/keys":
		keys, err := w.key.JWKS()
		return answer(200, string(keys)), err
	case home + "/token", home + "/access_token":
		return w.exchange(r), nil
	}
	if r.Header.Get("Authorization") != "Bearer "+access {
		return answer(401, "who are you"), nil
	}
	if at == home+"/userinfo" && w.info != nil {
		return answer(200, w.info), nil
	}
	if strings.HasSuffix(at, "/user/teams") {
		return answer(200, w.teams), nil
	}
	pages := w.api[at]
	n := w.calls[at]
	if n >= len(pages) {
		return answer(404, "no "+at), nil
	}
	w.calls[at]++
	w.asked = append(w.asked, r.URL.Query())
	if status, ok := pages[n]["status"].(int); ok {
		return answer(status, pages[n]), nil
	}
	return answer(200, pages[n]), nil
}

// exchange trades the code for tokens, once everything about the sign-in is right.
func (w *world) exchange(r *http.Request) *http.Response {
	_ = r.ParseForm()
	id, pass, basic := r.BasicAuth()
	if !basic {
		id, pass = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	verifier := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	switch {
	case id != "control8" || pass != secret:
		return answer(401, object{"error": "invalid_client", "error_description": "The provided client secret is invalid."})
	case r.PostForm.Get("code") != "the-code" || r.PostForm.Get("redirect_uri") != redirect || base64.RawURLEncoding.EncodeToString(verifier[:]) != w.challenge:
		return answer(200, object{"error": "bad_verification_code"})
	}
	return answer(200, object{"access_token": access, "token_type": "Bearer", "id_token": w.idToken(w.key.PrivateKey)})
}

func newWorld(t *testing.T, s standIn) *world {
	key, err := mockoidc.RandomKeypair(2048)
	if err != nil {
		t.Fatal(err)
	}
	return &world{standIn: s, t: t, key: key, calls: map[string]int{}}
}

// provider is Control 8's side, connected to the world instead of the internet.
func (w *world) provider(c Config) *Provider {
	if c.Issuer == "" {
		c.Issuer = w.issuer
	}
	c.ClientID, c.RedirectURL = "control8", redirect
	if c.ClientSecret == "" {
		c.ClientSecret = secret
	}
	if c.GroupsClaim == "" {
		c.GroupsClaim = "groups"
	}
	p := New(c)
	p.client.Transport = w
	return p
}

// signIn goes through the whole sign-in as a browser would.
func (w *world) signIn(p *Provider) (Person, error) {
	w.t.Helper()
	a := NewAttempt()
	to, err := p.Start(a)
	if err != nil {
		return Person{}, err
	}
	u, err := url.Parse(to)
	if err != nil {
		w.t.Fatal(err)
	}
	q := u.Query()
	if q.Get("state") != a.State || q.Get("code_challenge_method") != "S256" || q.Get("redirect_uri") != redirect || strings.Contains(to, secret) {
		w.t.Fatalf("asked with %v", q)
	}
	for _, scope := range strings.Fields(q.Get("scope")) {
		if !slices.Contains(w.scopes, scope) {
			w.t.Fatalf("%s does not know the scope %s and would refuse everybody", w.issuer, scope)
		}
	}
	w.challenge, w.nonce = q.Get("code_challenge"), q.Get("nonce")
	return p.Finish(w.t.Context(), "the-code", a)
}

var oidcScopes = []string{"openid", "profile", "email"}

// AUTH-001, AUTH-003, AUTH-007: people of every provider sign in with their groups, wherever that provider keeps them. What each one knows
// and sends is taken from its documentation and from what it says about itself.
func TestAUTH007_EveryProvider(t *testing.T) {
	groups := []string{"platform", "shop-devs"}
	ada := object{"name": "Ada Lovelace", "email": "ada@acme.com"}
	with := func(more object) object {
		all := maps.Clone(ada)
		maps.Copy(all, more)
		return all
	}
	for name, c := range map[string]struct {
		standIn
		Config
		want []string
	}{
		"Okta": {standIn: standIn{issuer: "https://acme.okta.com", scopes: append([]string{"groups"}, oidcScopes...), token: with(object{"groups": groups})}, want: groups},
		"Okta, a server of its own, without the groups scope": {standIn: standIn{issuer: "https://acme.okta.com/oauth2/default", scopes: oidcScopes, token: with(object{"groups": groups})}, want: groups},
		"Google": {standIn: standIn{issuer: google, scopes: append([]string{googleScope}, oidcScopes...), token: with(object{"hd": "acme.com"}), info: object{"sub": "ada-1"},
			api: map[string][]object{googleGroups: {
				{"memberships": []object{{"groupKey": object{"id": "platform@acme.com"}}, {"groupKey": object{"id": "friends@example.org"}}}, "nextPageToken": "2"},
				{"memberships": []object{{"groupKey": object{"id": "shop-devs@acme.com"}}}}}}},
			Config: Config{Organizations: []string{"Acme.com"}}, want: []string{"acme.com", "platform@acme.com", "shop-devs@acme.com"}},
		"Entra": {standIn: standIn{issuer: entraID, scopes: append([]string{"User.Read", "offline_access"}, oidcScopes...), described: object{"msgraph_host": "graph.microsoft.com"},
			token: object{"name": "Ada Lovelace", "email": "ada@acme.com", "groups": groups}}, want: groups},
		"Entra, app roles": {standIn: standIn{issuer: entraID, scopes: append([]string{"User.Read"}, oidcScopes...), described: object{"msgraph_host": "graph.microsoft.com"},
			token: with(object{"roles": groups})}, Config: Config{GroupsClaim: "roles"}, want: groups},
		"Entra, in more than 200 groups": {standIn: standIn{issuer: entraID, scopes: append([]string{"User.Read"}, oidcScopes...), described: object{"msgraph_host": "graph.microsoft.us"},
			token: with(object{"_claim_names": object{"groups": "src1"}, "_claim_sources": object{"src1": object{"endpoint": "https://graph.windows.net/x"}}}),
			api: map[string][]object{"https://graph.microsoft.us/v1.0/me/transitiveMemberOf": {
				{"value": []object{{"@odata.type": "#microsoft.graph.group", "id": "platform"}, {"@odata.type": "#microsoft.graph.directoryRole", "id": "role"}},
					"@odata.nextLink": "https://graph.microsoft.us/v1.0/me/transitiveMemberOf?$skiptoken=2"},
				{"value": []object{{"@odata.type": "#microsoft.graph.group", "id": "shop-devs"}}}}}}, want: groups},
		"Entra, in no group": {standIn: standIn{issuer: entraID, scopes: append([]string{"User.Read"}, oidcScopes...), described: object{"msgraph_host": "graph.microsoft.com"}, token: ada}, want: []string{}},
		"GitLab.com": {standIn: standIn{issuer: "https://gitlab.com", scopes: append([]string{"read_api"}, oidcScopes...), token: with(object{"groups_direct": []string{"acme"}}),
			info: object{"sub": "ada-1", "groups": []string{"acme", "acme/shop", "acme-evil", "platform"}}}, Config: Config{Organizations: []string{"acme"}}, want: []string{"acme", "acme/shop"}},
		"GitLab of the company": {standIn: standIn{issuer: "https://git.acme.com", scopes: oidcScopes, token: ada, info: object{"sub": "ada-1", "groups": groups}}, want: groups},
		"Auth0": {standIn: standIn{issuer: "https://acme.eu.auth0.com/", scopes: oidcScopes, token: with(object{"https://c8.acme.com/groups": groups})},
			Config: Config{GroupsClaim: "https://c8.acme.com/groups"}, want: groups},
		"Cognito": {standIn: standIn{issuer: "https://cognito-idp.eu-west-1.amazonaws.com/eu-west-1_abc", scopes: oidcScopes, token: with(object{"cognito:groups": groups})},
			Config: Config{GroupsClaim: "cognito:groups"}, want: groups},
		"Keycloak":            {standIn: standIn{issuer: "https://id.acme.com/realms/acme", scopes: append([]string{"roles"}, oidcScopes...), token: with(object{"groups": groups}), info: object{"sub": "ada-1"}}, want: groups},
		"Authentik":           {standIn: standIn{issuer: "https://id.acme.com/application/o/control8/", scopes: oidcScopes, token: with(object{"groups": groups})}, want: groups},
		"Authelia":            {standIn: standIn{issuer: "https://auth.acme.com", scopes: append([]string{"groups"}, oidcScopes...), info: with(object{"sub": "ada-1", "groups": groups})}, want: groups},
		"Zitadel, roles":      {standIn: standIn{issuer: "https://acme.zitadel.cloud", scopes: oidcScopes, token: with(object{"urn:zitadel:iam:org:project:roles": object{"shop-devs": object{"1": "a"}, "platform": object{"1": "a"}}})}, Config: Config{GroupsClaim: "urn:zitadel:iam:org:project:roles"}, want: groups},
		"AD FS, one group":    {standIn: standIn{issuer: "https://sts.acme.com/adfs", scopes: append([]string{"allatclaims"}, oidcScopes...), token: with(object{"groups": "platform"})}, Config: Config{Scopes: []string{"openid", "allatclaims"}}, want: []string{"platform"}},
		"one without scopes":  {standIn: standIn{issuer: "https://sso.acme.com", scopes: append([]string{"groups"}, oidcScopes...), silent: true, token: with(object{"groups": groups})}, want: groups},
		"one without groups":  {standIn: standIn{issuer: "https://sso.acme.com", scopes: oidcScopes, token: ada}, want: []string{}},
		"groups that are odd": {standIn: standIn{issuer: "https://sso.acme.com", scopes: oidcScopes, token: with(object{"groups": []any{"a", 1}})}, want: []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, c.standIn)
			got, err := w.signIn(w.provider(c.Config))
			if err != nil {
				t.Fatal(err)
			}
			if want := (Person{Issuer: w.issuer, Subject: "ada-1", Email: "ada@acme.com", Name: "Ada Lovelace (ada@acme.com)", Groups: c.want}); !reflect.DeepEqual(got, want) {
				t.Fatalf("got  %+v\nwant %+v", got, want)
			}
		})
	}
}

// gitHubWorld has Ada, an active member of Acme, where she is in one team. She is in a team of another organization as well.
func gitHubWorld(issuer, api string) standIn {
	team := func(organization, slug string) object {
		return object{"slug": slug, "organization": object{"login": organization}}
	}
	return standIn{issuer: issuer, scopes: []string{"read:org"}, teams: []object{team("Acme", "Platform"), team("evil", "platform")},
		api: map[string][]object{api + "/user": {{"id": 42, "login": "ada", "name": "Ada Lovelace", "email": nil}}, api + "/user/memberships/orgs/Acme": {{"state": "active"}}}}
}

// AUTH-007, AUTH-008: GitHub has no ID token for people. The number of the account is who somebody is, and teams are their groups.
func TestAUTH007_GitHub(t *testing.T) {
	for issuer, api := range map[string]string{gitHubID: "https://api.github.com", "https://acme.ghe.com/login/oauth": "https://api.acme.ghe.com", "https://git.acme.com/login/oauth": "https://git.acme.com/api/v3"} {
		w := newWorld(t, gitHubWorld(issuer, api))
		got, err := w.signIn(w.provider(Config{Issuer: issuer + "/", Organizations: []string{"Acme"}}))
		if want := (Person{Issuer: issuer, Subject: "42", Name: "Ada Lovelace (ada)", Groups: []string{"acme", "acme/platform"}}); err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: %+v %v", issuer, got, err)
		}
	}
	w := newWorld(t, gitHubWorld(gitHubID, "https://api.github.com"))
	w.teams = nil
	for i := range teamsPerPage {
		w.teams = append(w.teams, object{"slug": fmt.Sprint("t", i), "organization": object{"login": "acme"}})
	}
	pages := 0
	p := w.provider(Config{Organizations: []string{"Acme"}})
	p.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/user/teams") {
			if pages++; r.URL.Query().Get("page") == "2" {
				return answer(200, w.teams[:1]), nil
			}
		}
		return w.RoundTrip(r)
	})
	if got, err := w.signIn(p); err != nil || pages != 2 || len(got.Groups) != 1+teamsPerPage+1 {
		t.Fatalf("%d pages, %d groups, %v", pages, len(got.Groups), err)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func reasonOf(err error) string {
	var f *Failure
	if errors.As(err, &f) {
		return f.Reason
	}
	return fmt.Sprint(err)
}

// AUTH-008: where anybody can have an account, only the people of the organization get in, and nobody brings in names from elsewhere.
func TestAUTH008_OnlyTheOrganization(t *testing.T) {
	googleWorld := func(domain any) standIn {
		return standIn{issuer: google, scopes: append([]string{googleScope}, oidcScopes...), token: object{"email": "eve@acme.com", "email_verified": true, "hd": domain},
			api: map[string][]object{googleGroups: {{"memberships": []object{{"groupKey": object{"id": "contractors@acme.com"}}}}}}}
	}
	lab := func(groups ...string) standIn {
		return standIn{issuer: "https://gitlab.com", scopes: oidcScopes, info: object{"sub": "ada-1", "groups": groups}}
	}
	outside := gitHubWorld(gitHubID, "https://api.github.com")
	outside.api, outside.teams = map[string][]object{"https://api.github.com/user": outside.api["https://api.github.com/user"]}, outside.teams[1:]
	invited := gitHubWorld(gitHubID, "https://api.github.com")
	invited.api["https://api.github.com/user/memberships/orgs/Acme"][0]["state"], invited.teams = "pending", nil
	for name, c := range map[string]struct {
		standIn
		organization string
	}{
		"a private Google account":              {googleWorld(nil), "acme.com"},
		"another Workspace":                     {googleWorld("evil.com"), "acme.com"},
		"a Workspace with a longer name":        {googleWorld("notacme.com"), "acme.com"},
		"no group on GitLab":                    {lab(), "acme"},
		"a group with a similar name":           {lab("acme-evil", "evil/acme", "platform"), "acme"},
		"somebody outside the organization":     {outside, "Acme"},
		"somebody who has not joined it so far": {invited, "Acme"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, c.standIn)
			if who, err := w.signIn(w.provider(Config{Organizations: []string{c.organization}})); reasonOf(err) != WrongOrganization || !reflect.DeepEqual(who, Person{}) {
				t.Fatalf("%+v %v", who, err)
			}
		})
	}
}

// AUTH-002, AUTH-003: whatever is wrong with an answer ends the sign-in with a reason, and never with fewer groups than somebody has. No
// reason has a secret in it.
func TestAUTH002_WrongAnswers(t *testing.T) {
	other, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	okta := func(token object) standIn {
		return standIn{issuer: "https://acme.okta.com", scopes: append([]string{"groups"}, oidcScopes...), token: token}
	}
	elsewhere := okta(nil)
	elsewhere.info = object{"sub": "somebody-else", "groups": []string{"platform"}}
	broken := okta(nil)
	broken.described = object{"userinfo_endpoint": "https://acme.okta.com/broken"}
	entra := standIn{issuer: entraID, scopes: append([]string{"User.Read"}, oidcScopes...), described: object{"msgraph_host": "graph.microsoft.com"}, token: object{"_claim_names": object{"groups": "src1"}, "_claim_sources": object{"src1": object{"endpoint": "https://graph.windows.net/x"}}},
		api: map[string][]object{"https://graph.microsoft.com/v1.0/me/transitiveMemberOf": {{"value": []object{}, "@odata.nextLink": "https://evil.example/v1.0/me"}}}}
	restricted := gitHubWorld(gitHubID, "https://api.github.com")
	restricted.api["https://api.github.com/user/memberships/orgs/Acme"][0] = object{"status": 403, "message": "the organization has enabled OAuth App access restrictions"}
	noAPI := standIn{issuer: google, scopes: append([]string{googleScope}, oidcScopes...), token: object{"hd": "acme.com", "email": "ada@acme.com"},
		api: map[string][]object{googleGroups: {{"status": 403, "error": "Cloud Identity API has not been used in project 1 before or it is disabled"}}}}
	tenants := standIn{issuer: "https://login.microsoftonline.com/{tenantid}/v2.0", scopes: oidcScopes}
	for name, c := range map[string]struct {
		standIn
		Config
		reason string
		key    *rsa.PrivateKey
	}{
		"a nonce of another sign-in":    {standIn: okta(object{"nonce": "x"}), reason: InvalidToken},
		"a token for another app":       {standIn: okta(object{"aud": "other"}), reason: InvalidToken},
		"a token of another issuer":     {standIn: okta(object{"iss": "https://evil.okta.com"}), reason: InvalidToken},
		"an old token":                  {standIn: okta(object{"exp": time.Now().Add(-time.Hour).Unix()}), reason: InvalidToken},
		"a token with another key":      {standIn: okta(nil), reason: InvalidToken, key: other},
		"a wrong client secret":         {standIn: okta(nil), Config: Config{ClientSecret: "wrong-one"}, reason: ExchangeFailed},
		"user info of somebody else":    {standIn: elsewhere, reason: GroupsUnavailable},
		"user info that fails":          {standIn: broken, reason: GroupsUnavailable},
		"a list that goes on elsewhere": {standIn: entra, reason: GroupsUnavailable},
		"GitHub refuses the app":        {standIn: restricted, Config: Config{Organizations: []string{"Acme"}}, reason: GroupsUnavailable},
		"Google's API is off":           {standIn: noAPI, Config: Config{Organizations: []string{"acme.com"}}, reason: GroupsUnavailable},
		"nobody at the address":         {standIn: okta(nil), Config: Config{Issuer: "https://typo.okta.com"}, reason: Unavailable},
		"an address for every tenant":   {standIn: tenants, Config: Config{Issuer: "https://login.microsoftonline.com/common/v2.0"}, reason: Unavailable},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, c.standIn)
			p := w.provider(c.Config)
			if c.key != nil {
				real := *w.key
				p.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
					if strings.HasSuffix(r.URL.Path, "/token") {
						return answer(200, object{"access_token": access, "id_token": w.idToken(c.key)}), nil
					}
					return w.RoundTrip(r)
				})
				w.key = &real
			}
			who, err := w.signIn(p)
			if reasonOf(err) != c.reason || !reflect.DeepEqual(who, Person{}) {
				t.Fatalf("%+v %v", who, err)
			}
			for _, hidden := range []string{secret, access, "wrong-one"} {
				if strings.Contains(err.Error(), hidden) {
					t.Fatalf("the reason has a secret in it: %v", err)
				}
			}
		})
	}
}

// AUTH-001: a slash too many or too few at the end of the issuer does not matter, and Check says what is wrong before anybody tries. A
// code only works with the verifier of the browser that asked for it.
func TestAUTH001_Lookup(t *testing.T) {
	for given, own := range map[string]string{"https://acme.eu.auth0.com": "https://acme.eu.auth0.com/", "https://acme.okta.com/": "https://acme.okta.com"} {
		w := newWorld(t, standIn{issuer: own, scopes: oidcScopes})
		p := w.provider(Config{Issuer: given})
		if err := p.Check(); err != nil {
			t.Fatal(err)
		}
		if who, err := w.signIn(p); err != nil || who.Issuer != own {
			t.Fatalf("%+v %v", who, err)
		}
		if _, err := p.Finish(context.Background(), "the-code", NewAttempt()); reasonOf(err) != ExchangeFailed {
			t.Fatalf("a code without its verifier: %v", err)
		}
	}
	w := newWorld(t, standIn{issuer: "https://acme.okta.com"})
	if err := w.provider(Config{Issuer: "https://typo.okta.com"}).Check(); reasonOf(err) != Unavailable {
		t.Fatal(err)
	}
}

// AUTH-008: Google is told which accounts to offer, and an address cannot change the question for its groups.
func TestAUTH008_GoogleQuestions(t *testing.T) {
	w := newWorld(t, standIn{issuer: google, scopes: append([]string{googleScope}, oidcScopes...), token: object{"hd": "acme.com", "email": `o'neil\@acme.com`, "iss": "accounts.google.com"},
		api: map[string][]object{googleGroups: {{}}}})
	p := w.provider(Config{Issuer: google + "/", Organizations: []string{"acme.com"}})
	if to, err := p.Start(NewAttempt()); err != nil || !strings.Contains(to, "&hd=acme.com&") {
		t.Fatal(to, err)
	}
	who, err := w.signIn(p)
	if err != nil || who.Issuer != google {
		t.Fatalf("%+v %v", who, err)
	}
	if got := w.asked[0].Get("query"); !strings.HasPrefix(got, `member_key_id == 'o\'neil\\@acme.com' && `) {
		t.Fatal(got)
	}
}

// AUTH-003: whoever decides about a request sees the account next to the name, because people can often choose their name themselves.
func TestAUTH003_NameWithAccount(t *testing.T) {
	for _, c := range []struct {
		token object
		want  string
	}{
		{object{"name": "Ada", "preferred_username": "mallory", "email": "m@acme.com"}, "Ada (mallory)"},
		{object{"name": "Ada", "email": "m@acme.com"}, "Ada (m@acme.com)"},
		{object{"name": "ada", "preferred_username": "Ada"}, "Ada"},
		{object{"preferred_username": "ada", "email": "ada@acme.com"}, "ada"},
		{object{"name": "Ada"}, "Ada (ada-1)"},
	} {
		w := newWorld(t, standIn{issuer: "https://sso.acme.com", scopes: []string{"openid", "profile", "email"}, token: c.token})
		if got, err := w.signIn(w.provider(Config{})); err != nil || got.Name != c.want {
			t.Errorf("%v: %q, %v, want %q", c.token, got.Name, err, c.want)
		}
	}
}
