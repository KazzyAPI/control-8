package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/oauth2-proxy/mockoidc"

	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/store"
)

// connect makes m the company's identity provider.
func (e *env) connect(m *mockoidc.MockOIDC, organizations ...string) {
	c := e.s.cfg
	c.OIDCIssuer, c.OIDCClientID, c.OIDCClientSecret, c.OIDCGroupsClaim, c.OIDCName = m.Issuer(), m.Config().ClientID, m.Config().ClientSecret, "groups", "Acme"
	c.OIDCOrganizations = organizations
	e.s.company = newCompany(c)
}

// oidcFlow signs in with the identity provider the way a browser does, and returns the answer to the request that comes back from it.
// tamper changes the state on the way.
func oidcFlow(t *testing.T, e *env, m *mockoidc.MockOIDC, tamper bool) *httptest.ResponseRecorder {
	t.Helper()
	w := e.do("GET", "/auth/login", "", nil)
	if w.Code != 302 {
		t.Fatalf("login = %d %s", w.Code, w.Body)
	}
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := noFollow.Get(w.Header().Get("Location"))
	if err != nil || resp.StatusCode != 302 {
		t.Fatalf("authorize: %v %v", err, resp)
	}
	cb := resp.Header.Get("Location")
	u, _ := http.NewRequest("GET", cb, nil)
	q := u.URL.Query()
	if tamper {
		q.Set("state", "evil")
	}
	r := httptest.NewRequest("GET", "/auth/callback?"+q.Encode(), nil)
	for _, c := range w.Result().Cookies() {
		r.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	return rec
}

// AUTH-001..006, AUTH-023, AUTH-032: an approver gets a session without any role. Groups are read again at every sign-in (AUTH-004), and
// a token has the role its owner has now (AUTH-032). Somebody without any access lands on /no-access. A changed state goes back to the
// login page with the reason and is recorded (AUTH-002).
func TestM3_OIDCLoginGroupsTokens(t *testing.T) {
	m, err := mockoidc.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer m.Shutdown()
	e := newEnv(t)
	e.connect(m)
	e.s.db.Exec(`INSERT INTO namespace(id,slug,display_name,environment_tier,approver_group,created_at,updated_at) VALUES('ns_1','shop','Shop','prod','shop-approvers','x','x')`)
	e.s.db.Exec(`INSERT INTO role_binding(id,idp_group,namespace_id,role) VALUES('r1','shop-ops','shop','operator')`)

	login := func(groups ...string) *httptest.ResponseRecorder {
		m.QueueUser(&mockoidc.MockUser{Subject: "sub-1", Email: "a@x", Groups: groups})
		return oidcFlow(t, e, m, false)
	}
	me := func(rec *httptest.ResponseRecorder) (m2 map[string]any) {
		h := map[string]string{}
		for _, c := range rec.Result().Cookies() {
			if c.Name == cookieName {
				h["Cookie"] = c.Name + "=" + c.Value
			}
		}
		json.Unmarshal(e.do("GET", "/api/v1/me", "", h).Body.Bytes(), &m2)
		return
	}

	rec := login("shop-approvers")
	if rec.Code != 302 || rec.Header().Get("Location") != "/" {
		t.Fatalf("callback = %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if got := me(rec)["approver_for"]; len(got.([]any)) != 1 || got.([]any)[0] != "shop" {
		t.Fatalf("approver_for = %v", got)
	}
	if me(rec)["auth_method"] != "oidc" || me(rec)["subject"] != "sub-1" || e.audits("auth.login", "success") != 1 {
		t.Fatal("expected oidc session + audit")
	}

	rec = login("shop-ops")
	if ns := me(rec)["namespaces"].([]any); len(ns) != 1 || ns[0].(map[string]any)["role"] != "operator" {
		t.Fatalf("namespaces = %v", ns)
	}
	if got := me(rec)["approver_for"]; len(got.([]any)) != 0 {
		t.Fatalf("approver_for = %v", got)
	}
	var n int
	e.s.db.QueryRow(`SELECT count(*) FROM "user" WHERE subject='sub-1'`).Scan(&n)
	if n != 1 {
		t.Fatalf("users = %d", n)
	}

	shopNS := "shop"
	syncTokens(t, e, auth.TokenDef{Name: "ci", OwnerSub: "sub-1", Namespace: &shopNS, Role: "admin", SHA256: auth.HashToken("c8_x"), ExpiresAt: store.Ts(time.Now().Add(time.Hour))})
	tr := e.do("GET", "/api/v1/me", "", map[string]string{"Authorization": "Bearer c8_x"})
	var tm map[string]any
	json.Unmarshal(tr.Body.Bytes(), &tm)
	if tr.Code != 200 || tm["namespaces"].([]any)[0].(map[string]any)["role"] != "operator" || tm["subject"] != nil {
		t.Fatalf("token me = %d %v", tr.Code, tm)
	}

	if rec = login("nobody"); rec.Header().Get("Location") != "/no-access" {
		t.Fatalf("no-access redirect = %s", rec.Header().Get("Location"))
	}

	m.QueueUser(&mockoidc.MockUser{Subject: "sub-1", Groups: []string{"shop-ops"}})
	if rec = oidcFlow(t, e, m, true); rec.Code != 303 || rec.Header().Get("Location") != "/login?error=invalid_state" || len(rec.Result().Cookies()) != 1 {
		t.Fatalf("tampered state = %d %v", rec.Code, rec.Header())
	}
	if e.audits("auth.login", "denied") != 1 {
		t.Fatal("tampered state not audited")
	}
}

// AUTH-008: somebody from outside the organization is sent back with the reason. They get no account and no session, and it is recorded.
func TestAUTH008_StrangersGetNoAccount(t *testing.T) {
	m, err := mockoidc.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer m.Shutdown()
	e := newEnv(t)
	e.connect(m, "acme")
	m.QueueUser(&mockoidc.MockUser{Subject: "sub-eve", Groups: []string{"evil"}})
	w := oidcFlow(t, e, m, false)
	if w.Code != 303 || w.Header().Get("Location") != "/login?error=wrong_organization" || len(w.Result().Cookies()) != 1 || w.Result().Cookies()[0].MaxAge >= 0 {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
	for _, table := range []string{`"user"`, "session"} {
		if n, err := store.Value[int](e.s.db, `SELECT count(*) FROM `+table); err != nil || n != 0 {
			t.Fatalf("%d rows in %s %v", n, table, err)
		}
	}
	if e.audits("auth.login", "denied") != 1 {
		t.Fatal("not recorded")
	}
	m.QueueUser(&mockoidc.MockUser{Subject: "sub-ada", Groups: []string{"acme/shop", "evil"}})
	if w = oidcFlow(t, e, m, false); w.Code != 302 {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
	if groups, err := store.Value[string](e.s.db, `SELECT groups FROM "user"`); err != nil || groups != `["acme/shop"]` {
		t.Fatal(groups, err)
	}
}

// AUTH-009: everybody may ask how to sign in. Only a global admin learns what is wrong with the provider.
func TestAUTH009_SignInOptions(t *testing.T) {
	e := newEnv(t)
	ask := func(h map[string]string) string {
		t.Helper()
		w := e.do("GET", "/api/v1/sign-in", "", h)
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return strings.TrimSpace(w.Body.String())
	}
	const off = `{"provider":null,"callback_url":"http://localhost:8000/auth/callback","break_glass":true,"problem":null}`
	if got := ask(nil); got != off {
		t.Fatal(got)
	}
	glass, _ := e.login()
	e.s.cfg.OIDCIssuer, e.s.cfg.OIDCName = "http://127.0.0.1:1/realm", "Acme"
	e.s.company = newCompany(e.s.cfg)
	on := strings.Replace(off, "null", `"Acme"`, 1)
	if _, err := e.s.db.Exec(`INSERT INTO role_binding(id,idp_group,namespace_id,role) VALUES('r1','aa','a','admin')`); err != nil {
		t.Fatal(err)
	}
	for name, h := range map[string]map[string]string{"a stranger": nil, "a namespace admin": e.user("ada", `["aa"]`), "a wrong cookie": {"Cookie": cookieName + "=x"}} {
		if got := ask(h); got != on {
			t.Errorf("%s: %s", name, got)
		}
	}
	if got := ask(glass); !strings.Contains(got, `"problem":"idp_unavailable: `) || !strings.Contains(got, "connection refused") {
		t.Fatal(got)
	}
	if w := e.do("GET", "/auth/login", "", nil); w.Code != 303 || w.Header().Get("Location") != "/login?error=idp_unavailable" || len(w.Result().Cookies()) != 0 {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
}

// AUTH-002: over https a neighbouring host cannot plant the secrets of its own sign-in, which would make somebody work in an account of
// another person.
func TestAUTH002_AttemptCookie(t *testing.T) {
	m, err := mockoidc.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer m.Shutdown()
	e := newEnv(t)
	e.s.cfg.PublicURL = "https://c8.example"
	e.connect(m)
	c := e.do("GET", "/auth/login", "", nil).Result().Cookies()
	if len(c) != 1 || c[0].Name != "__Host-c8_oidc" || !c[0].Secure || !c[0].HttpOnly || c[0].Path != "/" || c[0].Domain != "" || c[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("%+v", c)
	}
	planted := map[string]string{"Cookie": "c8_oidc=state.nonce.verifier"}
	if w := e.do("GET", "/auth/callback?code=x&state=state", "", planted); w.Header().Get("Location") != "/login?error=invalid_state" {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
}

// AUTH-021: the bootstrap group makes the first global admin.
func TestM3_BootstrapAdmin(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 2; i++ {
		if err := auth.Bootstrap(e.s.db, "root"); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	e.s.db.QueryRow(`SELECT count(*) FROM role_binding WHERE idp_group='root' AND role='global_admin' AND namespace_id IS NULL`).Scan(&n)
	if n != 1 {
		t.Fatalf("bindings = %d", n)
	}
}
