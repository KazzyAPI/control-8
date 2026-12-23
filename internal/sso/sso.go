// Package sso signs people in with the identity provider of their company (05): any OpenID Connect provider, or GitHub, which has a way
// of its own. How one provider differs from another stays inside this package.
package sso

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/KazzyAPI/control-8/internal/outbound"
)

const (
	// answerTime is how long a provider may take for one answer, signInTime for everything after somebody came back from it.
	answerTime = 10 * time.Second
	signInTime = 30 * time.Second
	maxAnswer  = 4 << 20
	// gitHubPath ends the address of GitHub's own sign-in, on github.com and on GitHub Enterprise.
	gitHubPath = "/login/oauth"
)

// The reasons for a Failure. The login page explains each of them.
const (
	Unavailable       = "idp_unavailable"
	ExchangeFailed    = "code_exchange_failed"
	InvalidToken      = "invalid_id_token"
	GroupsUnavailable = "groups_unavailable"
	WrongOrganization = "wrong_organization"
)

// Failure says why nobody was signed in. The cause is for the log and for global admins.
type Failure struct {
	Reason string
	Cause  error
}

func (f *Failure) Error() string { return f.Reason + ": " + f.Cause.Error() }
func (f *Failure) Unwrap() error { return f.Cause }

// Config names the provider, and Control 8 as the provider knows it.
type Config struct {
	Issuer, ClientID, ClientSecret, RedirectURL string
	// GroupsClaim is the claim that holds the groups of a person.
	GroupsClaim string
	// Scopes replaces the scopes that Control 8 would ask for.
	Scopes []string
	// Organizations, if there are any, are the only ones whose people may sign in and whose groups count (AUTH-008).
	Organizations []string
}

// Person is somebody who signed in. Issuer and Subject say who it is; the rest may change (AUTH-003).
type Person struct {
	Issuer, Subject, Email, Name string
	Groups                       []string
}

// called is what others see of somebody: their name with their account, because an approver has to know who asks, and many providers let
// people choose any name for themselves (AUTH-003).
func called(name, account string) string {
	if name == "" || strings.EqualFold(name, account) {
		return account
	}
	return name + " (" + account + ")"
}

// Attempt holds the secrets of one sign-in, which the browser keeps until the provider sends the person back (AUTH-002).
type Attempt struct{ State, Nonce, Verifier string }

// NewAttempt makes the secrets of a new sign-in.
func NewAttempt() Attempt {
	return Attempt{State: oauth2.GenerateVerifier(), Nonce: oauth2.GenerateVerifier(), Verifier: oauth2.GenerateVerifier()}
}

// protocol is one way to sign people in.
type protocol interface {
	// settings returns the OAuth settings, and what else the provider wants to know when somebody is sent there.
	settings() (*oauth2.Config, []oauth2.AuthCodeOption, error)
	// person finds out who the token was given to.
	person(ctx context.Context, t *oauth2.Token, nonce string) (Person, error)
}

// Provider is the identity provider of the company.
type Provider struct {
	protocol
	organizations []string
	client        *http.Client
}

// New returns the provider with this configuration. It is only contacted when somebody signs in.
func New(c Config) *Provider {
	client := outbound.Client(answerTime)
	p := &Provider{organizations: c.Organizations, client: client}
	plain := strings.TrimSuffix(c.Issuer, "/")
	if strings.HasSuffix(plain, gitHubPath) {
		c.Issuer = plain
		p.protocol = &gitHub{Config: c, client: client}
		return p
	}
	if plain == google {
		c.Issuer = google
	}
	p.protocol = &openID{Config: c, client: client, issuer: Issuer{client: client}}
	return p
}

// Check reports why nobody could sign in now, as far as that shows without a person who tries.
func (p *Provider) Check() error {
	_, _, err := p.settings()
	return err
}

// Start returns the address at the provider that signs a person in.
func (p *Provider) Start(a Attempt) (string, error) {
	settings, extra, err := p.settings()
	if err != nil {
		return "", err
	}
	return settings.AuthCodeURL(a.State, append(extra, oidc.Nonce(a.Nonce), oauth2.S256ChallengeOption(a.Verifier))...), nil
}

// Finish exchanges the code that the person came back with, and returns who it is. Every error is a *Failure.
func (p *Provider) Finish(ctx context.Context, code string, a Attempt) (Person, error) {
	ctx, cancel := context.WithTimeout(oidc.ClientContext(ctx, p.client), signInTime)
	defer cancel()
	settings, _, err := p.settings()
	if err != nil {
		return Person{}, err
	}
	token, err := settings.Exchange(ctx, code, oauth2.VerifierOption(a.Verifier))
	if err != nil {
		return Person{}, &Failure{ExchangeFailed, err}
	}
	who, err := p.person(ctx, token, a.Nonce)
	if err != nil {
		return Person{}, err
	}
	if who.Groups == nil {
		who.Groups = []string{}
	}
	if len(p.organizations) > 0 {
		who.Groups = slices.DeleteFunc(who.Groups, p.foreign)
		if len(who.Groups) == 0 {
			return Person{}, &Failure{WrongOrganization, fmt.Errorf("%s (%s) does not belong to %s", who.Name, who.Subject, strings.Join(p.organizations, ", "))}
		}
	}
	return who, nil
}

// foreign reports whether a group belongs to none of the organizations: it is not the organization itself, nothing below it, and no
// address in its domain. Where anybody can have an account, anybody can also make up groups with the names that matter here.
func (p *Provider) foreign(group string) bool {
	group = strings.ToLower(group)
	return !slices.ContainsFunc(p.organizations, func(organization string) bool {
		own := strings.ToLower(organization)
		return group == own || strings.HasPrefix(group, own+"/") || strings.HasSuffix(group, "@"+own)
	})
}

// refusal is an answer of a provider's API that is not a success.
type refusal struct {
	status    int
	from, why string
}

func (r *refusal) Error() string {
	return fmt.Sprintf("%s answered HTTP %d: %s", r.from, r.status, r.why)
}

// get reads one answer of a provider's API in the name of the person who signs in.
func get[T any](ctx context.Context, client *http.Client, t *oauth2.Token, address string) (answer T, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return answer, err
	}
	t.SetAuthHeader(req)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return answer, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		return answer, err
	}
	if resp.StatusCode != http.StatusOK {
		return answer, &refusal{status: resp.StatusCode, from: req.URL.Host + req.URL.Path, why: string(body[:min(len(body), 500)])}
	}
	return answer, json.Unmarshal(body, &answer)
}
