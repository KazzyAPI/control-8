package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	rt "github.com/KazzyAPI/control-8/internal/runtime"
	"github.com/KazzyAPI/control-8/internal/store"
)

func forwarded(client string) map[string]string {
	return map[string]string{"X-Forwarded-For": "6.6.6.6, " + client}
}

func (e *env) glass(password, client string) int {
	return e.do("POST", "/auth/break-glass", `{"password":"`+password+`"}`, forwarded(client)).Code
}

// AUTH-013: behind an ingress everybody has the same address, so wrong guesses lock out the client that made them and nobody else.
// Inventing client addresses does not get round the limit of the connection.
func TestAUTH013_LockOutIsPerClient(t *testing.T) {
	e := newEnv(t)
	for range guessesPerClient {
		e.glass("x", "203.0.113.9")
	}
	if got := [2]int{e.glass(bgPass, "203.0.113.9"), e.glass(bgPass, "198.51.100.7")}; got != [2]int{429, 204} {
		t.Fatal(got)
	}
	for range guessesPerPeer - 1 {
		e.s.guesses.take("peer 10.0.0.1", guessesPerPeer, e.s.now())
	}
	if got := [2]int{e.glass("x", "198.51.100.8"), e.glass(bgPass, "198.51.100.9")}; got != [2]int{401, 429} {
		t.Fatal(got)
	}
}

// AUTH-013: the window slides, and keys that are over are forgotten.
func TestAUTH013_Limiter(t *testing.T) {
	l, now := newLimiter(time.Minute), time.Now()
	for i, want := range []bool{true, true, false} {
		if l.take("a", 2, now.Add(time.Duration(i)*20*time.Second)) != want {
			t.Fatalf("event %d", i)
		}
	}
	if !l.take("a", 2, now.Add(61*time.Second)) || !l.take("b", 1, now.Add(time.Hour)) || len(l.seen) != 1 {
		t.Fatal(l.seen)
	}
}

// DOM-009: people who are not signed in cannot fill the audit log.
func TestDOM009_StrangersCannotFillTheAuditLog(t *testing.T) {
	e := newEnv(t)
	for range guessesPerClient + maxStrangers + 20 {
		e.glass("x", "203.0.113.9")
		e.do("POST", "/api/v1/products", `{}`, map[string]string{"Authorization": "Bearer c8_nope"})
	}
	var n int
	e.s.db.QueryRow(`SELECT count(*) FROM audit_event`).Scan(&n)
	if n != guessesPerClient+maxStrangers {
		t.Fatalf("%d entries", n)
	}
}

// AUTH-005, UI-005: behind https the browser stays on https, and only this host can set the session cookie.
func TestAUTH005_HTTPS(t *testing.T) {
	e := newEnv(t)
	e.s.cfg.PublicURL = "https://c8.example.com"
	e.h = e.s.handler()
	w := e.do("POST", "/auth/break-glass", `{"password":"`+bgPass+`"}`, nil)
	c := w.Result().Cookies()[0]
	if c.Name != "__Host-c8_session" || !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Domain != "" {
		t.Fatal(c)
	}
	if w.Header().Get("Strict-Transport-Security") == "" {
		t.Fatal("no HSTS")
	}
	for name, want := range map[string]int{c.Name: 200, cookieName: 401} {
		if got := e.do("GET", "/api/v1/me", "", map[string]string{"Cookie": name + "=" + c.Value}).Code; got != want {
			t.Errorf("%s = %d", name, got)
		}
	}
}

// AUTH-014, GRT-040: a break-glass sign-in calls the webhook, and a receiver cannot send the notice on to another address.
func TestAUTH014_WebhookOnBreakGlass(t *testing.T) {
	e := newEnv(t)
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("the redirect was followed") }))
	defer other.Close()
	got, redirect := "", false
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = string(b)
		if redirect {
			http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
		}
	}))
	defer hook.Close()
	e.s.cfg.WebhookURL, e.s.cfg.WebhookSecret, e.s.hookBackoff = hook.URL, "s3cret", nil
	e.login()
	e.s.wg.Wait()
	if !strings.Contains(got, `"event":"break_glass.login"`) || !strings.Contains(got, `"ip":"10.0.0.1"`) || e.audits("webhook.failed", "failed") != 0 {
		t.Fatal(got)
	}
	redirect = true
	e.login()
	e.s.wg.Wait()
	if e.audits("webhook.failed", "failed") != 1 {
		t.Fatal("an undelivered notice is not recorded")
	}
}

// K8S-041: a revision that cannot be read or holds no objects is not applied, because pruning to nothing deletes the whole stack.
func TestK8S041_EmptyRevisionIsNotApplied(t *testing.T) {
	for name, rendered := range map[string]string{"empty": "[]", "unreadable": "{"} {
		t.Run(name, func(t *testing.T) {
			m := newM7(t)
			m.revision(cm)
			x := m.env.stack("a", "s1")
			mu := m.s.stackLock(x.ID)
			mu.Lock()
			_, d := m.deploy(m.op, 1)
			m.s.db.Exec(`UPDATE revision SET rendered=?`, rendered)
			mu.Unlock()
			m.s.wg.Wait()
			if got := m.get(d["id"].(string)); got["status"] != "failed" || len(m.drv.calls) != 0 || m.stack()["state"] != "draft" {
				t.Fatalf("%v %v", got, m.drv.calls)
			}
		})
	}
}

// deadlines records until when each Apply may run.
type deadlines struct {
	*fakeDriver
	at []time.Time
}

func (d *deadlines) Apply(ctx context.Context, p rt.Plan) (string, error) {
	at, _ := ctx.Deadline()
	d.at = append(d.at, at)
	return d.fakeDriver.Apply(ctx, p)
}

// K8S-054: a rollback has a time limit of its own; the failed rollout may have used up the first one.
func TestK8S054_RollbackHasItsOwnTime(t *testing.T) {
	m := newM10(t)
	m.firstManaged()
	m.script("bad", "ok")
	drv := &deadlines{fakeDriver: m.drv}
	m.s.drivers = func(string) (rt.Driver, error) { return drv, nil }
	if _, d := m.imageUpdate(m.op, "busybox:1.36"); m.rollout(d["id"].(string))["result"] != "rolled_back" || len(drv.at) != 2 || !drv.at[1].After(drv.at[0]) {
		t.Fatal(d, drv.at)
	}
}

// DOM-003: the name of a stack that was torn down is free again, for the same app on the same target.
func TestDOM003_NameIsFreeAfterTeardown(t *testing.T) {
	m := newM7(t)
	m.revision(cm)
	m.deploy(m.op, 1)
	m.s.wg.Wait()
	if w := m.do("DELETE", "/api/v1/namespaces/a/stacks/s1", `{"reason":"over","confirm_environment_tier":"non-prod"}`, m.aa); w.Code != 202 {
		t.Fatal(w.Body)
	}
	m.s.wg.Wait()
	if w := m.do("POST", "/api/v1/namespaces/a/stacks", `{"slug":"s1","asset":"web","target":"home"}`, m.op); w.Code != 201 || jm(w)["state"] != "draft" || jm(w)["desired_revision"] != nil {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	m.revision(cm)
	if _, d := m.deploy(m.op, 2); d["status"] != "queued" {
		t.Fatal(d)
	}
	m.s.wg.Wait()
	if m.stack()["state"] != "active" {
		t.Fatal(m.stack())
	}
}

// POL-R1: without a readable policy nothing is judged as allowed, and nothing is stored.
func TestPOL_UnreadablePolicyFailsClosed(t *testing.T) {
	m := newM7(t)
	m.must2(200, "PUT", "/api/v1/policies/global", `{"allow_privileged":true}`)
	m.s.db.Exec(`UPDATE policy SET rules='{'`)
	b, _ := json.Marshal(map[string]string{"safety_profile": "as_is", "manifests": cm})
	m.must2(500, "POST", "/api/v1/namespaces/a/stacks/s1/revisions", string(b))
	m.must2(500, "GET", "/api/v1/namespaces/a/policy/effective", "")
	if w := m.do("GET", "/api/v1/namespaces/a/stacks/s1/revisions", "", m.op); strings.Contains(w.Body.String(), "manifests") {
		t.Fatal(w.Body)
	}
}

func (m *m7) must2(want int, method, path, body string) {
	m.t.Helper()
	if w := m.do(method, path, body, m.admin); w.Code != want {
		m.t.Fatalf("%s %s = %d want %d: %s", method, path, w.Code, want, w.Body)
	}
}

// AUTH-022: the global rules are for people with a role somewhere.
func TestAUTH022_GlobalPolicyNeedsARole(t *testing.T) {
	p := newPRD(t)
	p.must(200, "GET", "/api/v1/policies/global", "", p.sop)
	if w := p.do("GET", "/api/v1/policies/global", "", p.none); w.Code != 403 && w.Code != 404 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

// API-005, GRT-011: asking for access to a place that exists and one that does not gets the same answer.
func TestGRT011_RequestRevealsNoPlaces(t *testing.T) {
	p := newPRD(t)
	ask := func(ns string, h map[string]string) string {
		w := p.do("POST", "/api/v1/access-grants", `{"target":"home","namespace":"`+ns+`","product":"shop","reason":"a hotfix for the shop","duration_minutes":30}`, h)
		return fmt.Sprint(w.Code, jm(w)["detail"])
	}
	for who, h := range map[string]map[string]string{"outsider": p.none, "operator": p.sop} {
		if unused, unknown := ask("d", h), ask("nowhere", h); unused != unknown || strings.HasPrefix(unused, "201") {
			t.Errorf("%s: %s\n%s", who, unused, unknown)
		}
	}
}

// MEM-006: two owners who remove each other at the same moment do not leave the product without one.
func TestMEM006_LastOwnerRace(t *testing.T) {
	p := newPRD(t)
	maker, bob, _, ga := p.setup17c()
	p.must(201, "POST", "/api/v1/products/pay/owners", `{"user":"usr_bob"}`, ga)
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i, c := range []struct {
		h     map[string]string
		other string
	}{{maker, "bob"}, {bob, "maker"}} {
		wg.Go(func() { codes[i] = p.do("DELETE", "/api/v1/products/pay/owners/usr_"+c.other, "", c.h).Code })
	}
	wg.Wait()
	owners, err := store.Strings(p.s.db, `SELECT user_id FROM product_owner WHERE product_id=(SELECT id FROM product WHERE slug='pay')`)
	if slices.Sort(codes); err != nil || len(owners) != 1 || codes[0] != 204 {
		t.Fatal(codes, owners, err)
	}
}

// MEM-007, MEM-008: a global admin steps in only when neither an owner nor a member of the group is somebody else than the requester.
func TestMEM008_NobodyElse(t *testing.T) {
	e := newEnv(t)
	if _, err := e.s.db.Exec(`INSERT INTO product(id,slug,name,approver_group,created_at,updated_at) VALUES('prd_x','x','X','apr','','')`); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"a", "b", "r"} {
		e.user(u, `[]`)
	}
	for _, c := range []struct {
		name            string
		owners, members []string
		requester       string
		want            bool
	}{
		{"an owner and a member", []string{"a"}, []string{"b"}, "r", false},
		{"the requester is one of two", []string{"a", "r"}, []string{"r"}, "r", false},
		{"only a member of the group", nil, []string{"b"}, "r", false},
		{"the only owner asks", []string{"a"}, nil, "a", true},
		{"nobody", nil, nil, "a", true},
	} {
		e.s.db.Exec(`DELETE FROM product_owner`)
		e.s.db.Exec(`UPDATE "user" SET groups='[]'`)
		for _, o := range c.owners {
			if _, err := e.s.db.Exec(`INSERT INTO product_owner(product_id,user_id,added_at) VALUES('prd_x',?,'')`, "usr_"+o); err != nil {
				t.Fatal(err)
			}
		}
		for _, m := range c.members {
			e.s.db.Exec(`UPDATE "user" SET groups='["apr"]' WHERE id=?`, "usr_"+m)
		}
		if alone, err := store.Value[bool](e.s.db, `SELECT `+nobodyElse(`?`, `?`)+` FROM product pr WHERE pr.slug='x'`, "usr_"+c.requester, "apr"); err != nil || alone != c.want {
			t.Errorf("%s: %t %v", c.name, alone, err)
		}
	}
}

// DOM-006: the comparison of two large texts that have nothing in common stays small.
func TestDiff_LargeTexts(t *testing.T) {
	text := func(mark string) (out []string) {
		for i := range 20_000 {
			out = append(out, fmt.Sprint(mark, i))
		}
		return out
	}
	start := time.Now()
	d := unified(text("a"), text("b"), "1", "2")
	if took := time.Since(start); took > 2*time.Second || strings.Count(d, "\n-a") != 20_000 || strings.Count(d, "\n+b") != 20_000 {
		t.Fatal(took, len(d))
	}
}

// AUTH-014: while an emergency session is open every global admin is told, and nobody else is.
func TestAUTH014_AdminsSeeAnOpenEmergencySession(t *testing.T) {
	e := newEnv(t)
	glass, _ := e.login()
	if w := e.do("POST", "/api/v1/role-bindings", `{"idp_group":"admins","role":"global_admin"}`, glass); w.Code != 201 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	admin, other := e.user("ada", `["admins"]`), e.user("vera", `["staff"]`)
	until := func(h map[string]string) string {
		t.Helper()
		var me Me
		if err := json.Unmarshal(e.do("GET", "/api/v1/me", "", h).Body.Bytes(), &me); err != nil {
			t.Fatal(err)
		}
		if me.BreakGlassUntil == nil {
			return ""
		}
		return *me.BreakGlassUntil
	}
	if until(admin) == "" || until(other) != "" {
		t.Fatalf("admin %q, somebody else %q", until(admin), until(other))
	}
	if w := e.do("POST", "/auth/logout", "", glass); w.Code != 204 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if got := until(admin); got != "" {
		t.Fatalf("after sign-out: %q", got)
	}
}
