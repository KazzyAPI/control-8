package api

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/KazzyAPI/control-8/internal/gitops"
	rt "github.com/KazzyAPI/control-8/internal/runtime"
	k8s "github.com/KazzyAPI/control-8/internal/runtime/kubernetes"
)

type gitRepo struct {
	*rel
	files  gitops.Files
	commit string
	err    error
}

func newGit(t *testing.T) *gitRepo {
	g := &gitRepo{rel: newRel(t), commit: strings.Repeat("1", 40)}
	g.s.cfg.GitWebURL = "https://git.test/apps/blob/main"
	g.s.git.fetch = func(context.Context) (string, gitops.Files, error) { return g.commit, g.files, g.err }
	g.files = map[string]string{
		"apps/shop/cart/app.yaml":   "name: Cart\naccessLevel: prod\nimage: ghcr.io/acme/cart\nbindings: [{group: cart-devs, role: operator}]\nenvironments:\n  dev: {manifests: [job.yaml]}\n  prod: {manifests: [job.yaml]}\n",
		"apps/shop/cart/job.yaml":   job("ghcr.io/acme/cart:1"),
		"apps/ghost/thing/app.yaml": "name: Thing\n",
	}
	return g
}

// sync reads the repository twice: the second poll reports how the deployments of the first one ended.
func (g *gitRepo) sync() map[string]map[string]any {
	g.t.Helper()
	g.s.syncGit(context.Background())
	g.s.wg.Wait()
	g.s.syncGit(context.Background())
	out := map[string]map[string]any{}
	for _, i := range g.must(200, "GET", "/api/v1/gitops", "", g.admin)["items"].([]any) {
		m := i.(map[string]any)
		out[m["application"].(string)] = m
		for _, e := range m["environments"].([]any) {
			out[e.(map[string]any)["environment"].(string)] = e.(map[string]any)
		}
	}
	return out
}

func (g *gitRepo) deployments() (n int) {
	g.s.db.QueryRow(`SELECT count(*) FROM deployment WHERE requested_by='git'`).Scan(&n)
	return
}

// GIT-005..GIT-008: a merge creates the app, its bindings, its places and its releases; the UI cannot edit them.
// A new version ships everywhere once. An operator may still go back to an older revision by hand; Git takes over again with the next
// commit.
func TestGIT005_MergeReleases(t *testing.T) {
	g := newGit(t)
	st := g.sync()
	if st["cart"]["error"] != nil || st["dev"]["status"] != "synced" || st["prod"]["status"] != "synced" {
		t.Fatal(st)
	}
	if e, _ := st["thing"]["error"].(string); !strings.Contains(e, "does not exist") {
		t.Fatalf("a broken app is not reported: %v", st["thing"])
	}
	d := g.must(200, "GET", "/api/v1/namespaces/p/stacks/cart/deployments", "", g.admin)["items"].([]any)[0].(map[string]any)
	if d["status"] != "succeeded" || d["requested_by"] != "git" || d["trigger"] != "git" || d["release_mode"] != "automatic" {
		t.Fatal(d)
	}
	r := g.must(200, "GET", "/api/v1/namespaces/p/stacks/cart/revisions/1", "", g.admin)
	if r["origin"] != "git" || r["git_commit"] != g.commit {
		t.Fatal(r)
	}
	if n := g.deployments(); n != 2 {
		t.Fatalf("%d deployments after two syncs of one commit", n)
	}
	dev := g.user("dev", `["cart-devs"]`)
	g.must(200, "GET", "/api/v1/products/shop/applications/cart", "", dev)
	for name, c := range map[string][3]string{
		"revision":  {"POST", "/api/v1/namespaces/a/stacks/cart/revisions", `{"safety_profile":"as_is","manifests":"x"}`},
		"image":     {"POST", "/api/v1/namespaces/p/stacks/cart/image-updates", `{"workload":"CronJob/j","container":"c","image":"ghcr.io/acme/cart:2","reason":"x","confirm_environment_tier":"prod"}`},
		"teardown":  {"DELETE", "/api/v1/namespaces/a/stacks/cart", `{"reason":"x"}`},
		"settings":  {"PATCH", "/api/v1/products/shop/applications/cart", `{"name":"X"}`},
		"placement": {"POST", "/api/v1/products/shop/applications/cart/stacks", `{"environment":"qa"}`},
		"delete":    {"DELETE", "/api/v1/products/shop/applications/cart", ``},
	} {
		w := g.do(c[0], c[1], c[2], g.admin)
		if m := jm(w); w.Code != 409 || m["code"] != "git_managed" || m["url"] != "https://git.test/apps/blob/main/apps/shop/cart" {
			t.Errorf("%s = %d %s", name, w.Code, w.Body)
		}
	}
	g.commit = strings.Repeat("2", 40)
	g.files["apps/shop/cart/job.yaml"] = job("ghcr.io/acme/cart:2")
	if st = g.sync(); st["prod"]["status"] != "synced" || st["prod"]["revision"] != float64(2) || g.deployments() != 4 {
		t.Fatal(st, g.deployments())
	}
	b := `{"revision":1,"confirm_safety_profile":"managed_rollout","confirm_environment_tier":"prod"}`
	g.must(202, "POST", "/api/v1/namespaces/p/stacks/cart/deployments", b, g.sop)
	g.s.wg.Wait()
	if st = g.sync(); st["prod"]["status"] != "held" || g.deployments() != 4 {
		t.Fatal(st["prod"], g.deployments())
	}
}

// GIT-009: the same gate stands between a merge and production.
// What is fixed at the source goes out with the next sync. An environment that keeps people in the loop gets the revision and waits. A
// database change waits for a person, and a newer commit replaces the request.
func TestGIT009_MergeDoesNotSkipTheGate(t *testing.T) {
	g := newGit(t)
	g.set(`{"critical":0,"high":1,"medium":0,"low":0}`)
	st := g.sync()
	if st["dev"]["status"] != "synced" || st["prod"]["status"] != "blocked" || !strings.Contains(st["prod"]["message"].(string), "1 known vulnerabilities") {
		t.Fatal(st)
	}
	if n := g.audits("git.release", "failed"); n != 1 {
		t.Errorf("%d audit rows for one blocked release", n)
	}
	g.set(clean)
	if st = g.sync(); st["prod"]["status"] != "synced" {
		t.Fatal(st["prod"])
	}
	g.files["apps/shop/cart/app.yaml"] = strings.Replace(g.files["apps/shop/cart/app.yaml"], "  prod:", "  staging: {manifests: [job.yaml]}\n  prod:", 1)
	n := g.deployments()
	if st = g.sync(); st["staging"]["status"] != "waiting" || g.deployments() != n {
		t.Fatal(st["staging"], g.deployments(), n)
	}
	db := strings.Replace(g.files["apps/shop/cart/app.yaml"], "  prod: {", "  prod: {database_services: [CronJob/j], ", 1)
	g.files["apps/shop/cart/app.yaml"], g.files["apps/shop/cart/job.yaml"] = db, job("ghcr.io/acme/cart:2")
	st = g.sync()
	var pending string
	g.s.db.QueryRow(`SELECT id FROM deployment WHERE requested_by='git' AND status='pending_approval'`).Scan(&pending)
	if st["prod"]["status"] != "waiting" || pending == "" {
		t.Fatal(st["prod"])
	}
	g.files["apps/shop/cart/job.yaml"] = job("ghcr.io/acme/cart:3")
	g.sync()
	if d := g.dep(pending); d["status"] != "cancelled" {
		t.Fatal(d)
	}
}

// GIT-010, GIT-011: an unreadable or emptied repository changes nothing; a removed folder releases the app and deletes no workload.
// SET-003: a repository that was read but holds no app yet counts as connected.
func TestSET003_EmptyRepositoryIsConnected(t *testing.T) {
	g := newGit(t)
	files := g.files
	g.files = nil
	g.sync()
	if m := g.must(200, "GET", "/api/v1/gitops", "", g.admin); m["commit"] != g.commit || m["error"] == nil {
		t.Fatal(m)
	}
	g.files = files
	g.sync()
	if m := g.must(200, "GET", "/api/v1/gitops", "", g.admin); m["error"] != nil {
		t.Fatal(m)
	}
}

// A repository without any app counts as emptied. Everybody sees the state of their own products only.
func TestGIT010_NothingIsTornDown(t *testing.T) {
	g := newGit(t)
	g.sync()
	path := func() any {
		return g.must(200, "GET", "/api/v1/products/shop/applications/cart", "", g.admin)["git_path"]
	}
	files := g.files
	g.files, g.err = nil, errors.New("Get \"https://git.test\": timeout")
	g.sync()
	g.err = nil
	g.sync()
	if path() == nil || g.must(200, "GET", "/api/v1/gitops", "", g.admin)["error"] == nil {
		t.Fatal("an empty answer released the app")
	}
	broken := map[string]string{"apps/shop/cart/app.yaml": "name: [", "apps/ghost/thing/app.yaml": files["apps/ghost/thing/app.yaml"]}
	g.files = broken
	if g.sync(); path() == nil {
		t.Fatal("a broken file released the app")
	}
	delete(broken, "apps/shop/cart/app.yaml")
	g.sync()
	if path() != nil {
		t.Fatal("still managed after the folder was removed")
	}
	s := g.must(200, "GET", "/api/v1/namespaces/p/stacks/cart", "", g.admin)
	if s["state"] != "active" || s["git"] != nil || g.drv.has("teardown") {
		t.Fatal(s)
	}
	var n int
	g.s.db.QueryRow(`SELECT count(*) FROM role_binding WHERE idp_group='cart-devs'`).Scan(&n)
	if n != 0 {
		t.Fatal("the binding outlived its file")
	}
	if l := g.must(200, "GET", "/api/v1/gitops", "", g.none)["items"].([]any); len(l) != 0 {
		t.Fatal(l)
	}
}

// ADO-001..003 (D-171): `adopt: true` is asked for in Git, only the first deployment looks at it, and a refusal changes nothing.
// The flag alone makes no new revision.
func TestADO001_AdoptFromGit(t *testing.T) {
	g := newGit(t)
	g.edit("  prod: {manifests: [job.yaml]}\n", "")
	g.edit("dev: {", "dev: {adopt: true, ")
	g.drv.adopt = &rt.Error{Code: "spec_change_detected", Detail: "CronJob/j: Different: spec.schedule"}
	if st := g.sync(); st["dev"]["status"] != "failed" || slices.Contains(g.drv.calls, "apply") {
		t.Fatal(st["dev"], g.drv.calls)
	}
	g.drv.adopt = nil
	g.files["apps/shop/cart/job.yaml"] = strings.Replace(job("ghcr.io/acme/cart:1"), "name: j", "name: k", 1)
	if st := g.sync(); st["dev"]["status"] != "synced" || slices.Contains(g.drv.calls, "apply") {
		t.Fatal(st["dev"], g.drv.calls)
	}
	n := len(g.drv.calls)
	g.edit("adopt: true, ", "")
	if g.sync(); len(g.drv.calls) != n {
		t.Fatal(g.drv.calls[n:])
	}
	g.edit("dev: {", "dev: {adopt: true, ")
	g.files["apps/shop/cart/job.yaml"] = job("ghcr.io/acme/cart:2")
	if g.sync(); slices.Contains(g.drv.calls[n:], "adopt") || !slices.Contains(g.drv.calls[n:], "apply") {
		t.Fatal(g.drv.calls[n:])
	}
}

// ADO-001: with nothing there yet, the flag does no harm.
func TestADO001_NothingRuns(t *testing.T) {
	g := newGit(t)
	g.edit("dev: {", "dev: {adopt: true, ")
	g.drv.adopt = errors.New("nothing runs")
	if st := g.sync(); st["dev"]["status"] != "synced" || !slices.Contains(g.drv.calls, "apply") {
		t.Fatal(st["dev"], g.drv.calls)
	}
}

// LOG-001, LOG-002: pods carry the names logs are found by, and adding them restarts nothing that is unchanged.
// When something else changes, a workload of a revision from before the names stays as it was.
func TestLOG001_NamesAndLink(t *testing.T) {
	g := newGit(t)
	g.s.cfg.LogsURL = "https://logs.test/?q={product}/{app}/{environment}/{namespace}"
	g.sync()
	x := g.stack("a", "cart")
	labels := func(n int) map[string]any {
		v, err := g.s.revision(x.ID, n)
		if err != nil {
			t.Fatal(err)
		}
		return k8s.Dig(k8s.PodTemplate(v.Rendered[0]), "metadata", "labels").(map[string]any)
	}
	if l := labels(1); l["control-8/product"] != "shop" || l["control-8/app"] != "cart" || l["control-8/environment"] != "dev" {
		t.Fatal(l)
	}
	if u := g.must(200, "GET", "/api/v1/namespaces/a/stacks/cart", "", g.sop)["logs_url"]; u != "https://logs.test/?q=shop/cart/dev/a" {
		t.Fatal(u)
	}
	g.s.db.Exec(`UPDATE revision SET rendered=replace(replace(replace(rendered,'"control-8/product":"shop",',''),'"control-8/app":"cart",',''),'"control-8/environment":"dev",','') WHERE stack_id=?`, x.ID)
	if labels(1)["control-8/app"] != nil {
		t.Fatal("the test did not remove the names")
	}
	g.files["apps/shop/cart/job.yaml"] += "---\napiVersion: v1\nkind: ConfigMap\nmetadata: {name: extra}\n"
	if g.sync(); labels(2)["control-8/app"] != nil {
		t.Fatal("a restart for names alone")
	}
	g.files["apps/shop/cart/job.yaml"] = job("ghcr.io/acme/cart:2")
	if g.sync(); labels(3)["control-8/app"] != "cart" {
		t.Fatal(labels(3))
	}
}
