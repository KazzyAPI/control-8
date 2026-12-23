package api

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/oauth2-proxy/mockoidc"

	"github.com/KazzyAPI/control-8/internal/image"
)

const cartRel = "/api/v1/products/shop/applications/cart/environments/"

func (g *gitRepo) edit(old, new string) {
	g.t.Helper()
	f := g.files["apps/shop/cart/app.yaml"]
	if !strings.Contains(f, old) {
		g.t.Fatalf("%q is not in the file", old)
	}
	g.files["apps/shop/cart/app.yaml"] = strings.Replace(f, old, new, 1)
}

// GIT-020: an app from Git reaches production only while its app.yaml says accessLevel: prod.
// Taking prod out of the file is no way around it, and the worker checks again.
func TestGIT020_AccessLevel(t *testing.T) {
	g := newGit(t)
	g.edit("accessLevel: prod\n", "")
	st := g.sync()
	if st["dev"]["status"] != "synced" || st["prod"]["status"] != "locked" || !strings.Contains(st["prod"]["message"].(string), "apps/shop/cart/app.yaml") {
		t.Fatal(st)
	}
	by := `{"revision":1,"confirm_safety_profile":"managed_rollout","confirm_environment_tier":"prod"}`
	for who, h := range map[string]map[string]string{"operator": g.sop, "break-glass": g.admin} {
		if w := g.do("POST", "/api/v1/namespaces/p/stacks/cart/deployments", by, h); w.Code != 403 || jm(w)["code"] != "access_level" {
			t.Errorf("%s = %d %s", who, w.Code, w.Body)
		}
	}
	if w := g.do("POST", "/api/v1/products/shop/applications/cart/promote", `{"reason":"x"}`, g.admin); jm(w)["code"] != "git_managed" {
		t.Errorf("promoted past the file: %d %s", w.Code, w.Body)
	}
	g.edit("  prod: {manifests: [job.yaml]}\n", "")
	g.sync()
	if w := g.do("POST", "/api/v1/namespaces/p/stacks/cart/deployments", by, g.sop); jm(w)["code"] != "access_level" {
		t.Errorf("released from Git, still an app of Git = %d %s", w.Code, w.Body)
	}
	g.edit("  dev:", "  prod: {manifests: [job.yaml]}\n  dev:")
	g.edit("name: Cart\n", "name: Cart\naccessLevel: prod\n")
	if st = g.sync(); st["prod"]["status"] != "synced" {
		t.Fatal(st["prod"])
	}
	g.files["apps/shop/cart/job.yaml"] = job("ghcr.io/acme/cart:2")
	x := g.stack("p", "cart")
	x.Promoted = false
	if err := g.s.recheck(context.Background(), Deployment{}, x, Revision{}); err == nil || !strings.Contains(err.Error(), "access_level") {
		t.Fatal(err)
	}
	g.edit("accessLevel: prod", "accessLevel: production")
	if e, _ := g.sync()["cart"]["error"].(string); !strings.Contains(e, "accessLevel must be") {
		t.Fatal(e)
	}
}

// PRD-048: an operator sets up non-prod environments, in namespaces nobody else has.
// A Kubernetes namespace that somebody else made is not taken.
func TestPRD048_OperatorAddsEnvironments(t *testing.T) {
	p := newPRD(t)
	p.bind("rb_v", "vw", "", "shop", "viewer")
	const path = "/api/v1/products/shop/environments"
	add := func(want int, name, extra string, h map[string]string) string {
		t.Helper()
		c, _ := p.must(want, "POST", path, `{"name":"`+name+`","target":"home"`+extra+`}`, h)["code"].(string)
		return c
	}
	np := `,"tier":"non-prod"`
	for _, n := range []string{"test", "perf"} {
		add(201, n, np, p.sop)
	}
	n := p.must(200, "GET", "/api/v1/namespaces/shop-test", "", p.admin)
	if n["environment_tier"] != "non-prod" || p.audits2("namespace.create", "shop-test") != 1 {
		t.Fatal(n)
	}
	p.must(201, "POST", "/api/v1/products/shop/applications/api/stacks", `{"environment":"test"}`, p.sop)
	add(403, "x", np, p.user("vw", `["vw"]`))
	add(404, "x", np, p.none)
	add(403, "x", np+`,"namespace":"d"`, p.sop)
	add(400, "live", `,"tier":"prod","confirm_prod":"shop"`, p.sop)
	add(403, "live", `,"tier":"prod","confirm_prod":"shop","namespace":"d"`, p.sop)
	add(409, "test", np, p.sop)
	p.drv.exists = "shop-system"
	if c := add(409, "system", np, p.sop); c != "namespace_exists" {
		t.Fatal(c)
	}
	p.drv.nsErr = errors.New("forbidden")
	if c := add(503, "y", np, p.sop); c != "target_unreachable" {
		t.Fatal(c)
	}
	p.drv.nsErr = nil
	p.s.db.Exec(`INSERT INTO target(name,id,kind,environment_tier) VALUES('live','tgt_2','kubernetes','prod')`)
	if c := p.must(400, "POST", path, `{"name":"z","tier":"non-prod","target":"live"}`, p.sop)["code"]; c != "target_is_prod" {
		t.Fatal(c)
	}
	var left int
	p.s.db.QueryRow(`SELECT count(*) FROM namespace WHERE slug IN ('shop-x','shop-y','shop-z','shop-live','shop-system')`).Scan(&left)
	if left != 0 {
		t.Fatalf("%d namespaces left behind", left)
	}
}

func (p *prd) audits2(action, ns string) (n int) {
	p.s.db.QueryRow(`SELECT count(*) FROM audit_event WHERE action=? AND namespace_id=? AND outcome='success'`, action, ns).Scan(&n)
	return
}

func newVersioned(t *testing.T) *gitRepo {
	g := newGit(t)
	g.files["apps/shop/cart/job.yaml"] = job("ghcr.io/acme/cart")
	return g
}

func (g *gitRepo) image(ns string) string {
	g.t.Helper()
	v, err := g.s.desired(g.stack(ns, "cart"))
	if err != nil {
		g.t.Fatal(err)
	}
	if v == nil {
		return ""
	}
	return image.Parse(imagesOf(v.Rendered)[0]).Tagged()
}

// GIT-021: an image without a tag gets its version from a person; everything else still comes from the YAML.
// A merge keeps the version, and a second sync releases nothing. Prod has the same checks as for a merge. After a rollback by hand the
// same version can go out again. A tag in the YAML decides, and leaving it out later keeps what runs.
func TestGIT021_ReleaseAVersion(t *testing.T) {
	g := newVersioned(t)
	put := func(want int, env, version string, h map[string]string) map[string]any {
		t.Helper()
		m := g.must(want, "PUT", cartRel+env+"/release", `{"version":"`+version+`"}`, h)
		g.s.wg.Wait()
		return m
	}
	if w := g.do("PUT", cartRel+"dev/release", `{"version":"1"}`, g.sop); w.Code != 404 {
		t.Fatalf("before the first read = %d %s", w.Code, w.Body)
	}
	if st := g.sync(); st["dev"]["status"] != "waiting" || st["dev"]["message"] != noVersion || g.deployments() != 0 {
		t.Fatal(st)
	}
	put(202, "dev", "1.0", g.sop)
	if i := g.image("a"); i != "ghcr.io/acme/cart:1.0" {
		t.Fatal(i)
	}
	if m := g.must(200, "GET", cartRel+"dev/release", "", g.sop); m["status"] != "synced" || m["deployment_status"] != "succeeded" || m["version"] != "1.0" {
		t.Fatal(m)
	}
	d := g.must(200, "GET", "/api/v1/namespaces/a/stacks/cart/deployments", "", g.sop)["items"].([]any)[0].(map[string]any)
	if d["requested_by"] != "usr_sop" {
		t.Fatal(d["requested_by"])
	}
	g.edit("environments:", "description: Basket\nenvironments:")
	g.files["apps/shop/cart/job.yaml"] = strings.Replace(job("ghcr.io/acme/cart"), "name: j", "name: j2", 1)
	if g.sync(); g.image("a") != "ghcr.io/acme/cart:1.0" {
		t.Fatal(g.image("a"))
	}
	g.set(`{"critical":1,"high":0,"medium":0,"low":0}`)
	if m := put(202, "prod", "1.0", g.sop); m["status"] != "blocked" || g.image("p") != "" {
		t.Fatal(m)
	}
	g.set(clean)
	if g.sync(); g.image("p") != "ghcr.io/acme/cart:1.0" {
		t.Fatal("not released once clean")
	}
	put(202, "dev", "2.0", g.sop)
	g.must(202, "POST", "/api/v1/namespaces/a/stacks/cart/deployments", `{"revision":1,"confirm_safety_profile":"managed_rollout","confirm_environment_tier":"non-prod"}`, g.sop)
	g.s.wg.Wait()
	if g.image("a") != "ghcr.io/acme/cart:1.0" {
		t.Fatal(g.image("a"))
	}
	if put(202, "dev", "2.0", g.sop); g.image("a") != "ghcr.io/acme/cart:2.0" {
		t.Fatal(g.image("a"))
	}
	for _, v := range []string{"latest", "", "1 2", "../x", "1@sha256:0"} {
		put(400, "dev", v, g.sop)
	}
	put(400, "nowhere", "3", g.sop)
	g.bind("rb_v", "vw", "", "shop", "viewer")
	put(403, "dev", "3", g.user("vw", `["vw"]`))
	put(404, "dev", "3", g.none)
	g.edit("accessLevel: prod\n", "")
	g.sync()
	if m := put(403, "prod", "3", g.sop); m["code"] != "access_level" {
		t.Fatal(m)
	}
	g.files["apps/shop/cart/job.yaml"] = job("ghcr.io/acme/cart:9")
	if g.sync(); g.image("a") != "ghcr.io/acme/cart:9" {
		t.Fatal(g.image("a"))
	}
	if m := put(409, "dev", "3", g.sop); m["code"] != "version_in_git" {
		t.Fatal(m)
	}
	g.files["apps/shop/cart/job.yaml"] = job("ghcr.io/acme/cart")
	if g.sync(); g.image("a") != "ghcr.io/acme/cart:9" {
		t.Fatal(g.image("a"))
	}
}

// GIT-021, DOM-004: whoever released a version cannot approve its database change, also when a later sync files it.
// A newer version replaces the request.
func TestGIT021_NoSelfApproval(t *testing.T) {
	g := newVersioned(t)
	g.edit("  prod: {", "  prod: {database_services: [CronJob/j], ")
	g.sync()
	g.s.git.run.Lock()
	x := g.stack("p", "cart")
	g.s.db.Exec(`UPDATE stack SET git_version='1',git_version_by='usr_sopa' WHERE id=?`, x.ID)
	g.s.git.run.Unlock()
	g.sync()
	var id, by string
	g.s.db.QueryRow(`SELECT id,requested_by FROM deployment WHERE stack_id=? AND status='pending_approval'`, x.ID).Scan(&id, &by)
	if by != "usr_sopa" {
		t.Fatalf("%q filed by %q", id, by)
	}
	if w := g.do("POST", "/api/v1/deployments/"+id+"/approve", `{}`, g.sopa); w.Code != 403 && w.Code != 409 {
		t.Fatalf("approved their own release: %d %s", w.Code, w.Body)
	}
	g.must(202, "PUT", cartRel+"prod/release", `{"version":"2"}`, g.sop)
	if d := g.dep(id); d["status"] != "cancelled" {
		t.Fatal(d)
	}
}

// PIPE-001..PIPE-004: a GitHub Actions run releases with its own identity, only what app.yaml lists.
// An app that lists no pipeline accepts none. In the test the main branch may go to dev only.
func TestPIPE001_GitHubActions(t *testing.T) {
	m, err := mockoidc.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer m.Shutdown()
	g := newVersioned(t)
	g.s.cfg.PipelineIssuer = m.Issuer()
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	sign := func(k *rsa.PrivateKey, over map[string]any) map[string]string {
		kid, _ := m.Keypair.KeyID()
		c := map[string]any{"iss": m.Issuer(), "aud": "http://localhost:8000", "sub": "repo:acme/cart:ref:refs/heads/main", "exp": time.Now().Add(time.Minute).Unix(), "iat": time.Now().Unix(),
			"repository": "acme/cart", "ref": "refs/heads/main", "event_name": "push", "actor": "octo", "sha": "abc", "run_id": "7"}
		maps.Copy(c, over)
		b64 := base64.RawURLEncoding.EncodeToString
		in := b64([]byte(`{"alg":"RS256","typ":"JWT","kid":"`+kid+`"}`)) + "." + b64([]byte(encode(c)))
		h := sha256.Sum256([]byte(in))
		sig, _ := rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA256, h[:])
		return map[string]string{"Authorization": "Bearer " + in + "." + b64(sig)}
	}
	good := sign(m.Keypair.PrivateKey, nil)
	put := func(want int, env string, h map[string]string) map[string]any {
		t.Helper()
		r := g.must(want, "PUT", cartRel+env+"/release", `{"version":"5"}`, h)
		g.s.wg.Wait()
		return r
	}
	g.sync()
	put(401, "dev", good)
	g.edit("environments:", "pipelines:\n  - {repository: acme/cart, environments: [dev]}\n  - {repository: acme/cart, ref: refs/tags/v*, environments: [prod]}\nenvironments:")
	g.sync()
	for name, h := range map[string]map[string]string{
		"other key":      sign(key, nil),
		"other audience": sign(m.Keypair.PrivateKey, map[string]any{"aud": "https://github.com/acme"}),
		"other issuer":   sign(m.Keypair.PrivateKey, map[string]any{"iss": "https://token.actions.githubusercontent.com"}),
		"expired":        sign(m.Keypair.PrivateKey, map[string]any{"exp": time.Now().Add(-time.Hour).Unix()}),
		"other repo":     sign(m.Keypair.PrivateKey, map[string]any{"repository": "evil/cart"}),
		"other branch":   sign(m.Keypair.PrivateKey, map[string]any{"ref": "refs/heads/main2"}),
		"pull request":   sign(m.Keypair.PrivateKey, map[string]any{"event_name": "pull_request_target"}),
		"no claims":      sign(m.Keypair.PrivateKey, map[string]any{"repository": "", "ref": ""}),
	} {
		if w := g.do("PUT", cartRel+"dev/release", `{"version":"5"}`, h); w.Code != 401 {
			t.Errorf("%s = %d %s", name, w.Code, w.Body)
		}
	}
	put(401, "prod", good)
	if g.image("a") != "" {
		t.Fatal("a refused pipeline released something")
	}
	for _, c := range [][2]string{{"GET", "/api/v1/products"}, {"GET", "/api/v1/me"}, {"DELETE", "/api/v1/products/shop/applications/cart"}} {
		if w := g.do(c[0], c[1], "", good); w.Code != 401 {
			t.Errorf("the pipeline identity opens %s = %d", c[1], w.Code)
		}
	}
	stranger := sign(m.Keypair.PrivateKey, map[string]any{"repository": "evil/cart"})
	for range maxStrangers {
		g.do("PUT", cartRel+"dev/release", `{"version":"5"}`, stranger)
	}
	if n := g.audits("release.request", "denied"); n != maxStrangers {
		t.Fatalf("%d audit entries, the limit for pipelines that no app lists is %d", n, maxStrangers)
	}
	put(202, "dev", good)
	if m := g.must(200, "GET", cartRel+"dev/release", "", good); m["status"] != "synced" || g.image("a") != "ghcr.io/acme/cart:5" {
		t.Fatal(m)
	}
	d := g.must(200, "GET", "/api/v1/namespaces/a/stacks/cart/deployments", "", g.sop)["items"].([]any)[0].(map[string]any)
	if d["trigger"] != "pipeline" || d["requested_by"] != "github:acme/cart" {
		t.Fatal(d)
	}
	tag := sign(m.Keypair.PrivateKey, map[string]any{"ref": "refs/tags/v5"})
	if put(202, "prod", tag); g.image("p") != "ghcr.io/acme/cart:5" {
		t.Fatal(g.image("p"))
	}
	var details string
	g.s.db.QueryRow(`SELECT details FROM audit_event WHERE action='release.request' AND outcome='success' AND auth_method='pipeline' LIMIT 1`).Scan(&details)
	if !strings.Contains(details, `"github_actor":"octo"`) || !strings.Contains(details, `"run_id":"7"`) {
		t.Fatal(details)
	}
}
