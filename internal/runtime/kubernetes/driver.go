package kubernetes

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"

	rt "github.com/KazzyAPI/control-8/internal/runtime"
)

// FieldManager is the only field manager Control 8 writes with (K8S-000).
const FieldManager = "control-8"

// Applier is the one server-side-apply call. It is separate because the fake dynamic client has no real server-side apply, so tests
// record the calls instead. An implementation must never force (K8S-043).
type Applier interface {
	Apply(ctx context.Context, gvr schema.GroupVersionResource, ns, name string, data []byte, dryRun bool) error
}

type dynApplier struct{ dyn dynamic.Interface }

func (a dynApplier) Apply(ctx context.Context, gvr schema.GroupVersionResource, ns, name string, data []byte, dryRun bool) error {
	force := false
	opts := metav1.PatchOptions{FieldManager: FieldManager, Force: &force}
	if dryRun {
		opts.DryRun = []string{metav1.DryRunAll}
	}
	_, err := a.dyn.Resource(gvr).Namespace(ns).Patch(ctx, name, types.ApplyPatchType, data, opts)
	return err
}

// Driver is the Kubernetes runtime.Driver (08, Apply). Every cluster write of Control 8 is one of its methods.
type Driver struct {
	dyn dynamic.Interface
	ssa Applier
}

var _ rt.Driver = (*Driver)(nil)

// NewDriver returns a driver for the cluster behind dyn.
func NewDriver(dyn dynamic.Interface) *Driver { return &Driver{dyn: dyn, ssa: dynApplier{dyn}} }

// classify maps a client error to the stable codes of 08, Failure modes. The text of a conflict names the other field managers
// (K8S-043).
func classify(err error, verb, what string) error {
	switch {
	case err == nil:
		return nil
	case apierrors.IsConflict(err):
		return &rt.Error{Code: "ownership_conflict", Detail: what + ": " + err.Error()}
	case apierrors.IsForbidden(err):
		return &rt.Error{Code: "forbidden_by_rbac", Detail: verb + " " + what}
	case apierrors.IsInvalid(err) || apierrors.IsBadRequest(err):
		return &rt.Error{Code: "invalid_manifests", Detail: what + ": " + err.Error()}
	}
	return &rt.Error{Code: verb + "_failed", Detail: what + ": " + err.Error()}
}

func isArgo(o *unstructured.Unstructured) bool {
	_, inst := o.GetLabels()["argocd.argoproj.io/instance"]
	_, track := o.GetAnnotations()["argocd.argoproj.io/tracking-id"]
	return inst || track
}

// live reads the object that has the name of o; nil when there is none.
func (d *Driver) live(ctx context.Context, ns string, o rt.Object) (*unstructured.Unstructured, error) {
	gvr, err := gvrOf(o)
	if err != nil {
		return nil, err
	}
	cur, err := d.dyn.Resource(gvr).Namespace(ns).Get(ctx, Str(o, "metadata", "name"), metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil, nil
	}
	return cur, classify(err, "get", Name(o))
}

// Precheck only reads: it looks at every object (K8S-041, K8S-042) and then dry-runs the apply of each (K8S-043), so any problem
// refuses the whole plan before the first write. An object that Argo CD manages is refused even when it also has our labels. A dry run
// needs the namespace; when that is missing, Apply does it after creating the namespace.
func (d *Driver) Precheck(ctx context.Context, p rt.Plan) error {
	for _, o := range p.Objects {
		cur, err := d.live(ctx, p.Stack.Namespace, o)
		switch {
		case err != nil:
			return err
		case cur == nil:
			continue
		case isArgo(cur):
			return &rt.Error{Code: "argo_managed", Detail: Name(o) + " is managed by Argo CD"}
		case cur.GetLabels()[stackLabel] != p.Stack.ID:
			return &rt.Error{Code: "ownership_conflict", Detail: Name(o) + " exists and is not owned by this stack"}
		}
	}
	exists, err := d.NamespaceExists(ctx, p.Stack.Namespace)
	if err != nil || !exists {
		return err
	}
	return d.dryRun(ctx, p)
}

func (d *Driver) dryRun(ctx context.Context, p rt.Plan) error {
	for _, o := range ordered(p.Objects) {
		if err := d.write(ctx, p.Stack.Namespace, o, true); err != nil {
			return err
		}
	}
	return nil
}

// write server-side applies one object, or only tries to. It never forces.
func (d *Driver) write(ctx context.Context, ns string, o rt.Object, dryRun bool) error {
	gvr, err := gvrOf(o)
	if err != nil {
		return err
	}
	data, err := json.Marshal(o)
	if err != nil {
		return &rt.Error{Code: "invalid_manifests", Detail: Name(o) + ": " + err.Error()}
	}
	return classify(d.ssa.Apply(ctx, gvr, ns, Str(o, "metadata", "name"), data, dryRun), "apply", Name(o))
}

// NamespaceExists only reads.
func (d *Driver) NamespaceExists(ctx context.Context, name string) (bool, error) {
	_, err := d.dyn.Resource(nsGVR).Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return false, nil
	}
	return err == nil, classify(err, "get", "Namespace/"+name)
}

// ensureNamespace creates the Kubernetes namespace when it is missing (K8S-011). An existing one is used as it is.
func (d *Driver) ensureNamespace(ctx context.Context, name string) (created bool, err error) {
	if exists, err := d.NamespaceExists(ctx, name); err != nil || exists {
		return false, err
	}
	ns := &unstructured.Unstructured{Object: rt.Object{"apiVersion": "v1", "kind": "Namespace"}}
	ns.SetName(name)
	ns.SetLabels(map[string]string{managedByLabel: "control-8", "control-8/namespace": name})
	_, err = d.dyn.Resource(nsGVR).Create(ctx, ns, metav1.CreateOptions{FieldManager: FieldManager})
	if apierrors.IsAlreadyExists(err) {
		return false, nil
	}
	return err == nil, classify(err, "create", "Namespace/"+name)
}

// Apply writes the plan in kind order. In a namespace it had to create, it dry-runs everything first.
func (d *Driver) Apply(ctx context.Context, p rt.Plan) (string, error) {
	var out strings.Builder
	created, err := d.ensureNamespace(ctx, p.Stack.Namespace)
	if err != nil {
		return "", err
	}
	if created {
		fmt.Fprintf(&out, "namespace %s created\n", p.Stack.Namespace)
		if err := d.dryRun(ctx, p); err != nil {
			return out.String(), err
		}
	}
	for _, o := range ordered(p.Objects) {
		if err := d.write(ctx, p.Stack.Namespace, o, false); err != nil {
			return out.String(), err
		}
		fmt.Fprintf(&out, "applied %s\n", Name(o))
	}
	return out.String(), nil
}

// Prune deletes what the stack has and the plan does not.
func (d *Driver) Prune(ctx context.Context, p rt.Plan) (string, error) {
	keep := map[string]bool{}
	for _, o := range p.Objects {
		keep[Name(o)] = true
	}
	return d.sweep(ctx, p.Stack, keep)
}

// Teardown deletes everything the stack has.
func (d *Driver) Teardown(ctx context.Context, s rt.Stack) (string, error) {
	return d.sweep(ctx, s, nil)
}

// sweep deletes the stack's labelled objects that are not in keep, in the background. PVCs are only reported (D-37) and objects of
// Argo CD are left alone (K8S-042). A kind that this cluster does not serve is skipped.
func (d *Driver) sweep(ctx context.Context, s rt.Stack, keep map[string]bool) (string, error) {
	var out strings.Builder
	background := metav1.DeletePropagationBackground
	for _, k := range kinds {
		res := d.dyn.Resource(k.gvr()).Namespace(s.Namespace)
		list, err := res.List(ctx, metav1.ListOptions{LabelSelector: stackLabel + "=" + s.ID})
		if apierrors.IsNotFound(err) {
			continue
		} else if err != nil {
			return out.String(), classify(err, "list", k.name)
		}
		for i := range list.Items {
			o := &list.Items[i]
			name := k.name + "/" + o.GetName()
			switch {
			case keep[name] || isArgo(o):
			case k.name == "PersistentVolumeClaim":
				fmt.Fprintf(&out, "kept %s\n", name)
			default:
				err := res.Delete(ctx, o.GetName(), metav1.DeleteOptions{PropagationPolicy: &background})
				if err != nil && !apierrors.IsNotFound(err) {
					return out.String(), classify(err, "delete", name)
				}
				fmt.Fprintf(&out, "deleted %s\n", name)
			}
		}
	}
	return out.String(), nil
}
