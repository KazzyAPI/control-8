//go:build k8s

package kubernetes

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	rt "github.com/KazzyAPI/control-8/internal/runtime"
)

const (
	adoptNS  = "c8-adopt"
	adoptDep = "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: web, labels: {team: a}}\nspec:\n  replicas: 1\n  selector: {matchLabels: {app: web}}\n  template:\n    metadata: {labels: {app: web}}\n    spec: {containers: [{name: web, image: registry.k8s.io/pause:3.9, env: [{name: TOKEN, value: hunter2}]}]}\n"
	adoptSvc = "apiVersion: v1\nkind: Service\nmetadata: {name: web}\nspec: {type: NodePort, selector: {app: web}, ports: [{port: 80}]}\n"
)

// ADO-001..004 (DSC-040..046) against a real API server: what kubectl applied is taken over without a restart.
// Nothing there yet makes it a normal first apply. A second try after a crash is fine. The release after an adoption owns every field, so
// it has no conflict, and what the YAML drops goes.
func TestKind_Adopt(t *testing.T) {
	d, dyn := kindDriver(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	nss := dyn.Resource(nsGVR)
	t.Cleanup(func() { nss.Delete(context.Background(), adoptNS, metav1.DeleteOptions{}) })
	for {
		_, err := nss.Create(ctx, &unstructured.Unstructured{Object: map[string]any{"apiVersion": "v1", "kind": "Namespace", "metadata": map[string]any{"name": adoptNS}}}, metav1.CreateOptions{})
		if err == nil {
			break
		} else if !apierrors.IsAlreadyExists(err) || ctx.Err() != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
	}
	plan := func(docs string) rt.Plan {
		objs, err := Parse(docs)
		if err != nil {
			t.Fatal(err)
		}
		r, _ := Render(objs, "stk_adopt", adoptNS, 1, "managed_rollout")
		return rt.Plan{Stack: rt.Stack{ID: "stk_adopt", Namespace: adoptNS}, Objects: r}
	}
	live := func(kind string) *unstructured.Unstructured {
		o, err := dyn.Resource(kindGVR(kind)).Namespace(adoptNS).Get(ctx, "web", metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	all := adoptDep + "---\n" + adoptSvc

	if _, adopted, err := d.Adopt(ctx, plan(all)); adopted || err != nil {
		t.Fatalf("empty namespace: %v %v", adopted, err)
	}
	cmd := exec.Command("kubectl", "--kubeconfig", os.Getenv("KUBECONFIG"), "-n", adoptNS, "apply", "-f", "-")
	cmd.Stdin = strings.NewReader(all)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s", out)
	}
	before, port := live("Deployment"), Dig(live("Service").Object, "spec", "ports")

	for name, c := range map[string]struct{ docs, code, says string }{
		"another value":       {strings.Replace(all, "hunter2", "other", 1), "spec_change_detected", "env"},
		"a forgotten setting": {strings.Replace(all, ", env: [{name: TOKEN, value: hunter2}]", "", 1), "spec_change_detected", "env"},
		"another image":       {strings.Replace(all, "pause:3.9", "pause:3.10", 1), "spec_change_detected", "image"},
		"a forgotten label":   {strings.Replace(all, ", labels: {team: a}", "", 1), "spec_change_detected", "metadata.labels.team"},
		"something new":       {all + "---\n" + cmDoc("new"), "not_found", "ConfigMap/new"},
	} {
		_, _, err := d.Adopt(ctx, plan(c.docs))
		if code(err) != c.code || !strings.Contains(err.Error(), c.says) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, k := range []string{"Deployment", "Service"} {
		if live(k).GetLabels()["control-8/stack"] != "" {
			t.Fatalf("a refused plan wrote to %s", k)
		}
	}
	helm := live("Service")
	helm.SetAnnotations(map[string]string{"meta.helm.sh/release-name": "web"})
	if _, err := dyn.Resource(kindGVR("Service")).Namespace(adoptNS).Update(ctx, helm, metav1.UpdateOptions{FieldManager: "kubectl-edit"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.Adopt(ctx, plan(all)); code(err) != "tool_managed" || !strings.Contains(err.Error(), "Helm") {
		t.Fatalf("helm: %v", err)
	}
	helm = live("Service")
	helm.SetAnnotations(nil)
	dyn.Resource(kindGVR("Service")).Namespace(adoptNS).Update(ctx, helm, metav1.UpdateOptions{FieldManager: "kubectl-edit"})

	out, adopted, err := d.Adopt(ctx, plan(all))
	if err != nil || !adopted || !strings.Contains(out, "Deployment/web") {
		t.Fatalf("adopt: %q %v %v", out, adopted, err)
	}
	after := live("Deployment")
	if after.GetUID() != before.GetUID() || after.GetGeneration() != before.GetGeneration() || after.GetLabels()["control-8/stack"] != "stk_adopt" {
		t.Fatalf("restarted or not labelled: generation %d -> %d, %v", before.GetGeneration(), after.GetGeneration(), after.GetLabels())
	}
	if a, b := port, Dig(live("Service").Object, "spec", "ports"); jsonOf(a) != jsonOf(b) {
		t.Fatalf("service ports %v -> %v", a, b)
	}
	if _, adopted, err := d.Adopt(ctx, plan(all)); !adopted || err != nil {
		t.Fatalf("again: %v %v", adopted, err)
	}
	next := plan(strings.Replace(strings.Replace(all, "pause:3.9", "pause:3.10", 1), ", env: [{name: TOKEN, value: hunter2}]", "", 1))
	if err := d.Precheck(ctx, next); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Apply(ctx, next); err != nil {
		t.Fatal(err)
	}
	if c := Containers(live("Deployment").Object); c[0]["image"] != "registry.k8s.io/pause:3.10" || c[0]["env"] != nil {
		t.Fatalf("next release: %v", c)
	}
}

func jsonOf(v any) string { b, _ := json.Marshal(v); return string(b) }
