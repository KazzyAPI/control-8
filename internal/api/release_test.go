package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/scan"
)

// rel is newPRD plus a scanner whose findings the test sets, a registry that maps each tag to a digest, and shop/prod on automatic release.
type rel struct {
	*prd
	mu sync.Mutex
	// vulns are the "vulnerabilities" of the report; with "" the scanner is down.
	vulns  string
	seen   []string
	digest string
}

func (e *rel) set(v string) { e.mu.Lock(); e.vulns = v; e.mu.Unlock() }

const clean = `{"critical":0,"high":0,"medium":0,"low":0}`

// A CronJob has an image but no replicas to wait for, so the fake driver is enough.
func job(image string) string {
	return "apiVersion: batch/v1\nkind: CronJob\nmetadata: {name: j}\nspec:\n  schedule: '0 0 * * *'\n  jobTemplate:\n    spec:\n      template:\n        spec:\n          containers:\n          - name: c\n            image: " + image + "\n"
}

func newRel(t *testing.T) *rel {
	e := &rel{prd: newPRD(t), vulns: clean, digest: strings.Repeat("a", 64)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Image string }
		json.NewDecoder(r.Body).Decode(&in)
		e.mu.Lock()
		defer e.mu.Unlock()
		e.seen = append(e.seen, in.Image)
		if e.vulns == "" {
			w.WriteHeader(500)
			return
		}
		io.WriteString(w, `{"image":"`+in.Image+`","vulnerabilities":`+e.vulns+`}`)
	}))
	t.Cleanup(srv.Close)
	WithScanner(scan.New(srv.URL, ""), func(_ context.Context, ref string) (string, error) {
		if strings.Contains(ref, "gone") {
			return "", errors.New("dial tcp 10.0.0.7:443: refused")
		}
		return "sha256:" + e.digest, nil
	})(e.s)
	e.must(200, "PATCH", "/api/v1/products/shop/environments/prod", `{"release_mode":"automatic"}`, e.admin)
	return e
}

func (e *rel) rev(ns, manifests, profile string) int {
	b, _ := json.Marshal(map[string]any{"safety_profile": profile, "manifests": manifests})
	return int(e.must(201, "POST", "/api/v1/namespaces/"+ns+"/stacks/api/revisions", string(b), e.sop)["number"].(float64))
}

func (e *rel) ship(ns string, rev int, profile, extra string, h map[string]string) (int, map[string]any) {
	w := e.do("POST", "/api/v1/namespaces/"+ns+"/stacks/api/deployments", `{"revision":`+string(rune('0'+rev))+`,"confirm_safety_profile":"`+profile+`","confirm_environment_tier":"prod"`+extra+`}`, h)
	return w.Code, jm(w)
}

func (e *rel) dep(id any) map[string]any {
	return e.must(200, "GET", "/api/v1/deployments/"+id.(string), "", e.admin)
}

// REL-001, REL-002, REL-003: an operator releases to prod with no grant and no approver when every check passes, and the scanned digest is what runs.
// The tag moves after the revision was made. Environments that did not opt in keep the grant and the approver, and a teardown is not a
// release.
func TestREL001_AutomaticRelease(t *testing.T) {
	e := newRel(t)
	n := e.rev("p", job("ghcr.io/acme/api:1"), "managed_rollout")
	e.s.db.Exec(`UPDATE "user" SET display_name='Sophie Lee' WHERE id='usr_sop'`)
	e.digest = strings.Repeat("b", 64)
	c, d := e.ship("p", n, "managed_rollout", "", e.sop)
	if c != 202 || d["status"] != "queued" || d["release_mode"] != "automatic" || d["grant_id"] != nil {
		t.Fatal(c, d)
	}
	e.s.wg.Wait()
	d = e.dep(d["id"])
	if d["status"] != "succeeded" || len(d["checks"].([]any)) != 4 || d["requested_by_name"] != "Sophie Lee" {
		t.Fatal(d)
	}
	want := "ghcr.io/acme/api:1@sha256:" + strings.Repeat("a", 64)
	for _, i := range e.seen {
		if i != want {
			t.Errorf("scanned %s, want %s", i, want)
		}
	}
	if len(e.seen) != 2 {
		t.Errorf("%d scans, want one at request and one at start", len(e.seen))
	}
	var rendered string
	e.s.db.QueryRow(`SELECT rendered FROM revision WHERE stack_id=(SELECT id FROM stack WHERE slug='api' AND k8s_namespace='p') AND number=?`, n).Scan(&rendered)
	if !strings.Contains(rendered, want) {
		t.Error("the applied objects are not pinned")
	}
	if !strings.Contains(e.do("GET", "/api/v1/audit?action=deployment.request", "", e.admin).Body.String(), `"release_mode":"automatic"`) {
		t.Error("the audit does not say why no grant was needed")
	}
	if c, _ := e.ship("p", n, "managed_rollout", "", e.both); c != 202 {
		t.Errorf("another operator = %d", c)
	}
	e.s.wg.Wait()
	for name, h := range map[string]map[string]string{"non-member": e.none, "approver without a role": e.sapr} {
		if c, _ := e.ship("p", n, "managed_rollout", "", h); c != 403 && c != 404 {
			t.Errorf("%s = %d", name, c)
		}
	}
	if c, d := e.ship("b", e.rev("b", job("ghcr.io/acme/api:1"), "managed_rollout"), "managed_rollout", "", e.sop); c != 403 || d["code"] != "grant_required" {
		t.Errorf("staging without automatic release = %d %v", c, d)
	}
	if c, d := e.ship("p", e.rev("p", job("ghcr.io/acme/api:1"), "as_is"), "as_is", "", e.sop); c != 403 || d["code"] != "grant_required" {
		t.Errorf("as_is has no automatic rollback, so it needs a grant: %d %v", c, d)
	}
	if w := e.do("DELETE", "/api/v1/namespaces/p/stacks/api", `{"reason":"x"}`, e.sop); w.Code != 403 {
		t.Errorf("teardown = %d", w.Code)
	}
}

// REL-003: with a list of registries in the policy, no other registry is contacted, not even to look up a digest.
func TestREL003_OnlyAllowedRegistriesAreAsked(t *testing.T) {
	e := newRel(t)
	var asked []string
	e.s.resolve = func(_ context.Context, ref string) (string, error) {
		asked = append(asked, ref)
		return "sha256:" + e.digest, nil
	}
	e.must(200, "PUT", "/api/v1/namespaces/p/policy", `{"allowed_registries":["ghcr.io/acme"]}`, e.admin)
	e.rev("p", job("registry.internal:5000/x:1"), "managed_rollout")
	e.rev("p", job("ghcr.io/acme/api:1"), "managed_rollout")
	if !slices.Equal(asked, []string{"ghcr.io/acme/api:1"}) {
		t.Errorf("asked about %v", asked)
	}
}

// REL-004: findings, an unreachable scanner and an unpinned revision each block, before any deployment row exists.
// An exception covers findings and never a missing report. The limit is a policy rule that a namespace can only make stricter.
func TestREL004_Blocks(t *testing.T) {
	e := newRel(t)
	n := e.rev("p", job("ghcr.io/acme/api:1"), "managed_rollout")
	for name, c := range map[string]struct {
		vulns, code, says string
		status            int
	}{
		"low finding":  {`{"critical":0,"high":0,"medium":0,"low":1}`, "image_vulnerable", "1 known vulnerability at or above the limit (any).", 422},
		"two findings": {`{"critical":1,"high":0,"medium":0,"low":1}`, "image_vulnerable", "2 known vulnerabilities at or above the limit (any).", 422},
		"unrated":      {`{"critical":0,"high":0,"medium":0,"low":0,"unknown":1}`, "image_vulnerable", "gets no security fixes any more.", 422},
		"scanner down": {"", "scan_unavailable", "", 503},
		"half report":  {`{"critical":0}`, "scan_unavailable", "", 503},
	} {
		e.set(c.vulns)
		if got, d := e.ship("p", n, "managed_rollout", "", e.sop); got != c.status || d["code"] != c.code || d["checks"] == nil || !strings.HasSuffix(d["detail"].(string), c.says) {
			t.Errorf("%s = %d %v", name, got, d)
		}
	}
	e.set("")
	if c, d := e.ship("p", n, "managed_rollout", `,"scan_exception":"we must"`, e.sop); c != 503 {
		t.Errorf("exception for an unreachable scanner = %d %v", c, d)
	}
	e.set(clean)
	e.s.db.Exec(`UPDATE revision SET rendered=replace(rendered,'@sha256:` + strings.Repeat("a", 64) + `','')`)
	if c, d := e.ship("p", n, "managed_rollout", "", e.sop); c != 422 || d["code"] != "image_not_pinned" {
		t.Errorf("unpinned = %d %v", c, d)
	}
	var rows int
	e.s.db.QueryRow(`SELECT count(*) FROM deployment`).Scan(&rows)
	if rows != 0 {
		t.Errorf("%d deployments were created", rows)
	}
	b, _ := json.Marshal(map[string]any{"safety_profile": "managed_rollout", "manifests": job("ghcr.io/acme/gone:1")})
	if w := e.do("POST", "/api/v1/namespaces/p/stacks/api/revisions", string(b), e.sop); w.Code != 422 || jm(w)["code"] != "image_unresolved" || strings.Contains(w.Body.String(), "10.0.0.7") {
		t.Errorf("unresolvable tag = %d %s", w.Code, w.Body)
	}
	e.must(200, "PUT", "/api/v1/policies/global", `{"allowed_safety_profiles":["managed_rollout","as_is"],"block_severity":"high"}`, e.admin)
	e.must(400, "PUT", "/api/v1/policies/global", `{"allowed_safety_profiles":["managed_rollout"],"block_severity":"none"}`, e.admin)
	n = e.rev("p", job("ghcr.io/acme/api:1"), "managed_rollout")
	e.set(`{"critical":0,"high":0,"medium":3,"low":1,"unknown":1}`)
	e.must(200, "PUT", "/api/v1/namespaces/p/policy", `{"block_severity":"medium"}`, e.admin)
	if c, d := e.ship("p", n, "managed_rollout", "", e.sop); c != 422 || d["detail"] != "3 known vulnerabilities at or above the limit (medium)." {
		t.Errorf("stricter namespace limit = %d %v", c, d)
	}
	e.must(200, "PUT", "/api/v1/namespaces/p/policy", `{"block_severity":"critical"}`, e.admin)
	if c, d := e.ship("p", n, "managed_rollout", "", e.sop); c != 202 {
		t.Errorf("medium findings under a high limit = %d %v", c, d)
	}
	e.s.wg.Wait()
}

// REL-004: people read why there is no report: the scanner needs longer than C8_SCANNER_TIMEOUT, fails, or is not there.
func TestREL004_SaysWhy(t *testing.T) {
	e := newRel(t)
	n := e.rev("p", job("ghcr.io/acme/api:1"), "managed_rollout")
	e.s.cfg.ScannerTimeout = time.Nanosecond
	if c, d := e.ship("p", n, "managed_rollout", "", e.sop); c != 503 || !strings.Contains(d["detail"].(string), "not done with ghcr.io/acme/api:1@sha256:") {
		t.Errorf("slow scanner = %d %v", c, d)
	}
	e.s.cfg.ScannerTimeout = time.Minute
	e.set("")
	if _, d := e.ship("p", n, "managed_rollout", "", e.sop); !strings.HasSuffix(d["detail"].(string), ": it answered HTTP 500.") {
		t.Errorf("failing scanner = %v", d)
	}
	e.s.scanner = scan.New("http://127.0.0.1:1", "")
	if _, d := e.ship("p", n, "managed_rollout", "", e.sop); !strings.HasSuffix(d["detail"].(string), ": it could not be reached.") {
		t.Errorf("no scanner there = %v", d)
	}
}

// REL-005: a vulnerability published between the request and the start blocks the apply; so does turning automatic release off.
func TestREL005_CheckedAgainAtStart(t *testing.T) {
	e := newRel(t)
	n := e.rev("p", job("ghcr.io/acme/api:1"), "managed_rollout")
	x := e.stack("p", "api")
	for name, c := range map[string]struct {
		before func()
		want   string
	}{
		"new finding":  {func() { e.set(`{"critical":1,"high":0,"medium":0,"low":0}`) }, "image_vulnerable"},
		"scanner gone": {func() { e.set("") }, "scan_unavailable"},
		"new rule": {func() {
			e.s.db.Exec(`UPDATE policy SET rules=json_set(rules,'$.allowed_registries',json('["ghcr.io/other"]'))`)
		}, "policy_violation"},
		"turned off": {func() { e.s.db.Exec(`UPDATE environment SET release_mode='approval'`) }, "release_mode_changed"},
	} {
		e.set(clean)
		e.s.db.Exec(`UPDATE policy SET rules=json_set(rules,'$.allowed_registries',json('[]'))`)
		e.s.db.Exec(`UPDATE environment SET release_mode='automatic' WHERE name='prod'`)
		mu := e.s.stackLock(x.ID)
		mu.Lock()
		code, d := e.ship("p", n, "managed_rollout", "", e.sop)
		if code != 202 {
			t.Fatal(name, code, d)
		}
		c.before()
		mu.Unlock()
		e.s.wg.Wait()
		if d = e.dep(d["id"]); d["status"] != "failed" || !strings.Contains(d["error"].(string), c.want) {
			t.Errorf("%s: %v %v", name, d["status"], d["error"])
		}
	}
	if e.drv.has("apply") {
		t.Fatal("something was applied")
	}
}

// REL-007: an exception needs a second person, covers only the findings that person saw, and nobody approves their own.
func TestREL007_Exception(t *testing.T) {
	e := newRel(t)
	n := e.rev("p", job("ghcr.io/acme/api:1"), "managed_rollout")
	two := `{"critical":0,"high":2,"medium":0,"low":0}`
	file := func() string {
		e.set(two)
		c, d := e.ship("p", n, "managed_rollout", `,"scan_exception":"not reachable from our code"`, e.sadm)
		if c != 202 || d["status"] != "pending_approval" || d["scan_exception"] == nil {
			t.Fatal(c, d)
		}
		return d["id"].(string)
	}
	id := file()
	if w := e.do("POST", "/api/v1/deployments/"+id+"/approve", "", e.sadm); w.Code != 403 {
		t.Fatalf("self approval = %d", w.Code)
	}
	if w := e.do("POST", "/api/v1/deployments/"+id+"/approve", "", e.sop); w.Code != 403 {
		t.Fatalf("an operator approved = %d", w.Code)
	}
	e.set(`{"critical":1,"high":2,"medium":0,"low":0}`)
	e.must(200, "POST", "/api/v1/deployments/"+id+"/approve", "", e.admin)
	e.s.wg.Wait()
	if d := e.dep(id); d["status"] != "failed" || !strings.Contains(d["error"].(string), "image_vulnerable") {
		t.Fatalf("a finding nobody accepted was released: %v", d)
	}
	id = file()
	e.must(200, "POST", "/api/v1/deployments/"+id+"/approve", "", e.admin)
	e.s.wg.Wait()
	if d := e.dep(id); d["status"] != "succeeded" {
		t.Fatal(d)
	}
}

// REL-008: a protected database still needs a second person in an automatic environment.
func TestREL008_DatabaseNeedsApproval(t *testing.T) {
	e := newRel(t)
	b, _ := json.Marshal(map[string]any{"safety_profile": "managed_rollout", "manifests": job("ghcr.io/acme/migrate:1"), "database_services": []string{"CronJob/j"}})
	n := int(e.must(201, "POST", "/api/v1/namespaces/p/stacks/api/revisions", string(b), e.sop)["number"].(float64))
	c, d := e.ship("p", n, "managed_rollout", "", e.sop)
	if c != 202 || d["status"] != "pending_approval" {
		t.Fatal(c, d)
	}
	e.must(200, "POST", "/api/v1/deployments/"+d["id"].(string)+"/approve", "", e.sadm)
	e.s.wg.Wait()
	if d = e.dep(d["id"]); d["status"] != "succeeded" {
		t.Fatal(d)
	}
}

// REL-009: only a global admin turns automatic release on, and only with a scanner; a product admin may turn it off.
func TestREL009_WhoTurnsItOn(t *testing.T) {
	e := newRel(t)
	const u = "/api/v1/products/shop/environments/staging"
	e.must(403, "PATCH", u, `{"release_mode":"automatic"}`, e.sadm)
	e.must(400, "PATCH", u, `{"release_mode":"yes"}`, e.admin)
	e.must(200, "PATCH", "/api/v1/products/shop/environments/prod", `{"release_mode":"approval"}`, e.sadm)
	for _, ns := range []string{"here", "elsewhere"} {
		e.must(201, "POST", "/api/v1/namespaces", `{"slug":"`+ns+`","display_name":"E","environment_tier":"prod","approver_group":"x"}`, e.admin)
	}
	e.must(201, "POST", "/api/v1/products/shop/environments", `{"name":"eu","tier":"prod","target":"home","namespace":"here","confirm_prod":"shop"}`, e.admin)
	e.must(200, "PATCH", "/api/v1/products/shop/environments/eu", `{"release_mode":"automatic"}`, e.admin)
	e.must(200, "PUT", "/api/v1/namespaces/elsewhere/policy", `{"allowed_products":["shop"]}`, e.admin)
	if m := e.must(200, "PATCH", "/api/v1/products/shop/environments/eu", `{"namespace":"elsewhere"}`, e.sadm); m["release_mode"] != "approval" {
		t.Fatalf("automatic release followed the environment to another namespace: %v", m)
	}
	e.s.scanner = nil
	if w := e.do("PATCH", u, `{"release_mode":"automatic"}`, e.admin); w.Code != 409 {
		t.Fatalf("without a scanner = %d", w.Code)
	}
}

// RED-009, RED-020, AUTH-043: a literal secret in a manifest reaches no reader, survives an edit, and is not echoed in errors.
func TestRED009_CanaryNeverLeaves(t *testing.T) {
	e := newRel(t)
	sub, _, _ := e.s.bus.Subscribe(nil)
	const canary = "canary-Pa55"
	m := "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: cfg}\ndata: {DB_PASSWORD: " + canary + ", color: blue}\n"
	n := e.rev("a", m, "as_is")
	got := e.must(200, "GET", "/api/v1/namespaces/a/stacks/api/revisions/2", "", e.sop)
	edited, _ := json.Marshal(map[string]any{"safety_profile": "as_is", "base_revision": n, "manifests": strings.Replace(got["manifests_input"].(string), "blue", "green", 1)})
	e.must(201, "POST", "/api/v1/namespaces/a/stacks/api/revisions", string(edited), e.sop)
	var stored string
	e.s.db.QueryRow(`SELECT manifests_input FROM revision WHERE number=3`).Scan(&stored)
	if !strings.Contains(stored, canary) || !strings.Contains(stored, "green") {
		t.Fatalf("the edit lost the value:\n%s", stored)
	}
	edited, _ = json.Marshal(map[string]any{"safety_profile": "as_is", "manifests": got["manifests_input"]})
	if w := e.do("POST", "/api/v1/namespaces/a/stacks/api/revisions", string(edited), e.sop); w.Code != 422 || jm(w)["code"] != "hidden_value_unresolved" {
		t.Fatalf("no base = %d %s", w.Code, w.Body)
	}
	e.drv.apply = errors.New(`ConfigMap "cfg" is invalid: data: "` + canary + `"`)
	d := e.must(202, "POST", "/api/v1/namespaces/a/stacks/api/deployments", `{"revision":3,"confirm_safety_profile":"as_is","confirm_environment_tier":"non-prod"}`, e.sop)
	e.s.wg.Wait()
	for _, u := range []string{"/api/v1/namespaces/a/stacks/api/revisions/2", "/api/v1/namespaces/a/stacks/api/revisions/3", "/api/v1/namespaces/a/stacks/api/revisions/3/diff?against=1",
		"/api/v1/namespaces/a/stacks/api/revisions", "/api/v1/deployments/" + d["id"].(string), "/api/v1/audit", "/api/v1/inventory"} {
		if b := e.do("GET", u, "", e.admin).Body.String(); strings.Contains(b, canary) {
			t.Errorf("%s shows the value", u)
		}
	}
	for len(sub.C) > 0 {
		if b, _ := json.Marshal(<-sub.C); strings.Contains(string(b), canary) {
			t.Errorf("an event carries the value: %s", b)
		}
	}
	var leaks int
	e.s.db.QueryRow(`SELECT (SELECT count(*) FROM deployment WHERE instr(COALESCE(error,'')||output,?1))+(SELECT count(*) FROM audit_event WHERE instr(details,?1))`, canary).Scan(&leaks)
	if leaks > 0 || strings.Contains(e.log.String(), canary) {
		t.Error("the value is in a deployment, an audit row or the log")
	}
}

// AUTH-006, D-166: whoever can see or approve something is not sent to the dead end.
func TestAUTH006_HasAccess(t *testing.T) {
	e := newEnv(t)
	e.user("ann", `[]`)
	e.s.db.Exec(`INSERT INTO product(id,slug,name,approver_group,created_at,updated_at) VALUES('p1','shop','Shop','shop-apr','x','x')`)
	has := func(groups ...string) bool {
		ok, err := e.s.hasAccess(e.s.as(&auth.Principal{ID: "usr_ann", UserID: "usr_ann", Groups: groups}))
		return ok && err == nil
	}
	if has() || !has("shop-apr") {
		t.Fatal("a product you are not in is no access; approving for it is")
	}
	e.s.db.Exec(`INSERT INTO product_owner(product_id,user_id,added_by,added_at) VALUES('p1','usr_ann','x','x')`)
	if !has() {
		t.Fatal("an owner has access")
	}
}

// REL-010, POL-R9: a database stays protected when the next revision forgets to declare it, or drops the workload.
func TestREL010_DatabaseDeclarationCarriesOver(t *testing.T) {
	e := newRel(t)
	b, _ := json.Marshal(map[string]any{"safety_profile": "managed_rollout", "manifests": job("ghcr.io/acme/migrate:1"), "database_services": []string{"CronJob/j"}})
	n := int(e.must(201, "POST", "/api/v1/namespaces/p/stacks/api/revisions", string(b), e.sop)["number"].(float64))
	_, d := e.ship("p", n, "managed_rollout", "", e.sop)
	e.must(200, "POST", "/api/v1/deployments/"+d["id"].(string)+"/approve", "", e.sadm)
	e.s.wg.Wait()
	for name, m := range map[string]string{"undeclared": job("ghcr.io/acme/migrate:2"), "removed": strings.Replace(job("ghcr.io/acme/api:1"), "{name: j}", "{name: other}", 1)} {
		c, d := e.ship("p", e.rev("p", m, "managed_rollout"), "managed_rollout", "", e.sop)
		if c != 202 || d["status"] != "pending_approval" {
			t.Errorf("%s: %d %v", name, c, d["status"])
			e.s.wg.Wait()
			continue
		}
		e.must(200, "POST", "/api/v1/deployments/"+d["id"].(string)+"/cancel", "", e.sop)
	}
	r := e.must(200, "GET", "/api/v1/namespaces/p/stacks/api/revisions", "", e.sop)
	for _, i := range r["items"].([]any) {
		m := i.(map[string]any)
		if m["number"].(float64) > float64(n) && strings.Contains(encode(m["inventory"]), `"name":"j"`) && !strings.Contains(encode(m["database_services"]), "CronJob/j") {
			t.Errorf("revision %v lost the declaration", m["number"])
		}
	}
}
