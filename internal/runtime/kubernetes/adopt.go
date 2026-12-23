package kubernetes

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/sets"
	"k8s.io/client-go/util/csaupgrade"

	"github.com/KazzyAPI/control-8/internal/image"
	rt "github.com/KazzyAPI/control-8/internal/runtime"
)

// handManagers are the field managers of people with kubectl (DSC-044). Anything else that owns spec fields is a tool.
var handManagers = sets.New("kubectl-client-side-apply", "kubectl-edit", "kubectl-create", "kubectl-patch", "kubectl-set", "kubectl-scale", "kubectl", "before-first-apply")

const (
	lastApplied  = "kubectl.kubernetes.io/last-applied-configuration"
	maxDiffNames = 6
)

// toolOf names the tool that already manages an object, or "".
func toolOf(o *unstructured.Unstructured) string {
	if isArgo(o) {
		return "Argo CD"
	}
	for k := range o.GetLabels() {
		if strings.HasPrefix(k, "kustomize.toolkit.fluxcd.io/") || strings.HasPrefix(k, "helm.toolkit.fluxcd.io/") {
			return "Flux"
		}
	}
	if _, ok := o.GetAnnotations()["meta.helm.sh/release-name"]; ok || o.GetLabels()[managedByLabel] == "Helm" {
		return "Helm"
	}
	if c := metav1.GetControllerOf(o); c != nil {
		return c.Kind + " " + c.Name
	}
	return ""
}

func refuse(code, format string, args ...any) error {
	return &rt.Error{Code: code, Detail: fmt.Sprintf(format, args...)}
}

// takeover is one object that passed every check: what will be written, and what ran when it was checked.
type takeover struct {
	want rt.Object
	live *unstructured.Unstructured
}

// Adopt takes over objects that run already and belong to nobody (D-171, DSC-040..046). It writes labels and field ownership and
// never a spec, so nothing restarts. adopted is false when none of the objects exists, which makes the plan a normal first apply.
// Everything is checked before the first write, and one problem refuses the whole plan. Objects that already belong to this stack were
// taken over by an earlier try.
func (d *Driver) Adopt(ctx context.Context, p rt.Plan) (output string, adopted bool, err error) {
	var todo []takeover
	var missing []string
	ours := 0
	for _, o := range ordered(p.Objects) {
		cur, err := d.live(ctx, p.Stack.Namespace, o)
		switch {
		case err != nil:
			return "", true, err
		case cur == nil:
			missing = append(missing, Name(o))
			continue
		case cur.GetLabels()[stackLabel] == p.Stack.ID:
			ours++
			continue
		}
		t, err := d.adoptable(ctx, p.Stack.Namespace, o, cur)
		if err != nil {
			return "", true, err
		}
		todo = append(todo, t)
	}
	if len(todo)+ours == 0 {
		return "", false, nil
	}
	if len(missing) > 0 {
		return "", true, refuse("not_found", "%s not in the cluster. Take over what runs first, and add new objects after.", strings.Join(missing, ", "))
	}
	var out strings.Builder
	for _, t := range todo {
		if err := d.takeOver(ctx, p.Stack.Namespace, t); err != nil {
			return out.String(), true, err
		}
		fmt.Fprintf(&out, "took over %s, unchanged\n", Name(t.want))
	}
	return out.String(), true, nil
}

// adoptable checks one live object against the YAML, with dry runs only. The refusal names settings and never their values, because a
// value can be a secret.
func (d *Driver) adoptable(ctx context.Context, ns string, o rt.Object, cur *unstructured.Unstructured) (takeover, error) {
	name := Name(o)
	switch {
	case cur.GetLabels()[stackLabel] != "":
		return takeover{}, refuse("ownership_conflict", "%s already belongs to another app in Control 8", name)
	case toolOf(cur) != "":
		return takeover{}, refuse("tool_managed", "%s is managed by %s. Remove it there first, or leave it there.", name, toolOf(cur))
	case Kind(o) == "Job":
		return takeover{}, refuse("not_adoptable", "%s: a Job cannot be taken over", name)
	}
	for _, m := range cur.GetManagedFields() {
		if m.Manager != FieldManager && !handManagers.Has(m.Manager) && m.Subresource == "" && ownsContent(m) {
			return takeover{}, refuse("ownership_conflict", "%s: %s also manages its settings", name, m.Manager)
		}
	}
	want, err := withoutPodLabels(o)
	if err != nil {
		return takeover{}, refuse("invalid_manifests", "%s: %v", name, err)
	}
	keepLiveImages(want, cur.Object)
	diff, err := d.differs(ctx, ns, want, cur)
	if err != nil {
		return takeover{}, err
	}
	if len(diff) > 0 {
		return takeover{}, refuse("spec_change_detected", "%s: the YAML is not what runs now. Different: %s. Make the YAML match, and change it after the app is taken over.", name, strings.Join(diff, ", "))
	}
	keepLastApplied(want, cur)
	gvr, err := gvrOf(want)
	if err != nil {
		return takeover{}, err
	}
	dry, err := d.dyn.Resource(gvr).Namespace(ns).Apply(ctx, cur.GetName(), &unstructured.Unstructured{Object: want},
		metav1.ApplyOptions{FieldManager: FieldManager, DryRun: []string{metav1.DryRunAll}})
	if err != nil {
		return takeover{}, classify(err, "check", name)
	}
	if dry.GetGeneration() != cur.GetGeneration() {
		return takeover{}, refuse("spec_change_detected", "%s: taking it over would change it", name)
	}
	return takeover{want, cur}, nil
}

// takeOver moves the field ownership from kubectl to Control 8 and applies the labels. The ownership patch carries the resource version,
// so it fails when the object changed since it was checked.
func (d *Driver) takeOver(ctx context.Context, ns string, t takeover) error {
	gvr, err := gvrOf(t.want)
	if err != nil {
		return err
	}
	name, res := Name(t.want), d.dyn.Resource(gvr).Namespace(ns)
	patch, err := csaupgrade.UpgradeManagedFieldsPatch(t.live, handManagers, FieldManager)
	if err != nil {
		return refuse("adopt_failed", "%s: %v", name, err)
	}
	if patch != nil {
		if _, err := res.Patch(ctx, t.live.GetName(), types.JSONPatchType, patch, metav1.PatchOptions{FieldManager: FieldManager}); err != nil {
			return classify(err, "adopt", name)
		}
	}
	if err := d.write(ctx, ns, t.want, false); err != nil {
		return err
	}
	now, err := res.Get(ctx, t.live.GetName(), metav1.GetOptions{})
	if err != nil {
		return classify(err, "get", name)
	}
	if now.GetUID() != t.live.GetUID() || now.GetGeneration() != t.live.GetGeneration() {
		return refuse("spec_change_detected", "%s changed while it was being taken over", name)
	}
	return nil
}

// ownsContent reports whether a field manager owns more than metadata and status. An entry that cannot be read counts as yes.
func ownsContent(m metav1.ManagedFieldsEntry) bool {
	if m.FieldsV1 == nil {
		return false
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(m.FieldsV1.GetRawBytes(), &fields) != nil {
		return true
	}
	delete(fields, "f:metadata")
	delete(fields, "f:status")
	return len(fields) > 0
}

// withoutPodLabels copies an object without Control 8's labels in the pod template, which would restart the pods. The copy goes through
// JSON because the API machinery only accepts the number types that produces.
func withoutPodLabels(o rt.Object) (rt.Object, error) {
	b, err := json.Marshal(o)
	if err != nil {
		return nil, err
	}
	u := &unstructured.Unstructured{}
	if err := u.UnmarshalJSON(b); err != nil {
		return nil, err
	}
	labels := Map(PodTemplate(u.Object), "metadata", "labels")
	for k := range labels {
		if strings.HasPrefix(k, "control-8/") || k == managedByLabel {
			delete(labels, k)
		}
	}
	return u.Object, nil
}

// keepLiveImages keeps the image that runs when only the digest is different: a prod revision is pinned and what runs may not be.
func keepLiveImages(want, live rt.Object) {
	for _, w := range Containers(want) {
		for _, l := range Containers(live) {
			if w["name"] == l["name"] && image.Parse(Str(w, "image")).Tagged() == image.Parse(Str(l, "image")).Tagged() {
				w["image"] = l["image"]
			}
		}
	}
}

// keepLastApplied carries kubectl's own annotation over, because a Deployment counts losing it as a new generation. The next release
// drops it.
func keepLastApplied(want rt.Object, live *unstructured.Unstructured) {
	v, ok := live.GetAnnotations()[lastApplied]
	if !ok {
		return
	}
	u := &unstructured.Unstructured{Object: want}
	a := u.GetAnnotations()
	if a == nil {
		a = map[string]string{}
	}
	a[lastApplied] = v
	u.SetAnnotations(a)
}

// differs lists the settings where want, completed with the cluster's own defaults, is not what runs. The defaults come from a dry-run
// create under another name, so a setting that the YAML forgets shows up now instead of being reset later. A Service gives up the
// addresses and node ports that the cluster allocates, because the live one holds them.
func (d *Driver) differs(ctx context.Context, ns string, want rt.Object, live *unstructured.Unstructured) ([]string, error) {
	gvr, err := gvrOf(want)
	if err != nil {
		return nil, err
	}
	probe := &unstructured.Unstructured{Object: runtime.DeepCopyJSON(want)}
	probe.SetName(strings.TrimRight(live.GetName()[:min(len(live.GetName()), 40)], "-.") + "-c8-check")
	if Kind(want) == "Service" {
		dropAllocated(probe.Object)
	}
	full, err := d.dyn.Resource(gvr).Namespace(ns).Create(ctx, probe, metav1.CreateOptions{DryRun: []string{metav1.DryRunAll}, FieldManager: FieldManager})
	if err != nil {
		return nil, classify(err, "check", Name(want))
	}
	out := paths("", settings(full.Object), settings(live.Object))
	out = append(out, extra("labels", probe.GetLabels(), live.GetLabels())...)
	out = append(out, extra("annotations", probe.GetAnnotations(), live.GetAnnotations())...)
	slices.Sort(out)
	if len(out) > maxDiffNames {
		out = append(out[:maxDiffNames], fmt.Sprintf("and %d more", len(out)-maxDiffNames))
	}
	return out, nil
}

// settings copies an object down to what its author decides: no metadata, no status and nothing that the cluster fills in.
func settings(o rt.Object) rt.Object {
	c, kind := runtime.DeepCopyJSON(o), Kind(o)
	for _, k := range []string{"apiVersion", "kind", "metadata", "status"} {
		delete(c, k)
	}
	switch kind {
	case "Service":
		dropAllocated(c)
		unstructured.RemoveNestedField(c, "spec", "healthCheckNodePort")
	case "PersistentVolumeClaim":
		unstructured.RemoveNestedField(c, "spec", "volumeName")
	case "ServiceAccount":
		delete(c, "secrets")
	case "CronJob":
		unstructured.RemoveNestedField(c, "spec", "jobTemplate", "metadata", "creationTimestamp")
		unstructured.RemoveNestedField(c, "spec", "jobTemplate", "spec", "template", "metadata", "creationTimestamp")
	default:
		unstructured.RemoveNestedField(c, "spec", "template", "metadata", "creationTimestamp")
	}
	return c
}

// dropAllocated removes what the cluster hands out to a Service.
func dropAllocated(o rt.Object) {
	unstructured.RemoveNestedField(o, "spec", "clusterIP")
	unstructured.RemoveNestedField(o, "spec", "clusterIPs")
	for _, p := range List(o, "spec", "ports") {
		delete(p, "nodePort")
	}
}

// clusterKeys are the labels and annotations that Kubernetes and kubectl write themselves.
var clusterKeys = []string{"control-8/", "deployment.kubernetes.io/", "pv.kubernetes.io/", "volume.", lastApplied, managedByLabel, "deprecated.daemonset.template.generation"}

// extra lists the live labels or annotations that the YAML does not have, or has with another value.
func extra(what string, want, live map[string]string) (out []string) {
	for k, v := range live {
		if slices.ContainsFunc(clusterKeys, func(p string) bool { return strings.HasPrefix(k, p) }) {
			continue
		}
		if w, ok := want[k]; !ok || w != v {
			out = append(out, "metadata."+what+"."+k)
		}
	}
	return out
}

// paths lists where a and b differ.
func paths(at string, a, b any) (out []string) {
	am, ok1 := a.(map[string]any)
	bm, ok2 := b.(map[string]any)
	if ok1 && ok2 {
		for _, k := range sets.List(sets.KeySet(am).Union(sets.KeySet(bm))) {
			out = append(out, paths(strings.TrimPrefix(at+"."+k, "."), am[k], bm[k])...)
		}
		return out
	}
	al, ok1 := a.([]any)
	bl, ok2 := b.([]any)
	if ok1 && ok2 && len(al) == len(bl) {
		for i := range al {
			out = append(out, paths(fmt.Sprintf("%s[%d]", at, i), al[i], bl[i])...)
		}
		return out
	}
	if !reflect.DeepEqual(a, b) {
		out = append(out, at)
	}
	return out
}
