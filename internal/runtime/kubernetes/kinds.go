package kubernetes

import (
	"slices"

	"k8s.io/apimachinery/pkg/runtime/schema"

	rt "github.com/KazzyAPI/control-8/internal/runtime"
)

// kind is one allowed kind, with the resource and the API version used to list and delete it. A workload carries a pod template.
type kind struct {
	name, resource, apiVersion string
	workload                   bool
}

// kinds is the K8S-021 allow-list, in the order in which objects are applied (08).
var kinds = []kind{
	{"ServiceAccount", "serviceaccounts", "v1", false},
	{"ConfigMap", "configmaps", "v1", false},
	{"PersistentVolumeClaim", "persistentvolumeclaims", "v1", false},
	{"Service", "services", "v1", false},
	{"NetworkPolicy", "networkpolicies", "networking.k8s.io/v1", false},
	{"Deployment", "deployments", "apps/v1", true},
	{"StatefulSet", "statefulsets", "apps/v1", true},
	{"DaemonSet", "daemonsets", "apps/v1", true},
	{"Job", "jobs", "batch/v1", true},
	{"CronJob", "cronjobs", "batch/v1", true},
	{"HorizontalPodAutoscaler", "horizontalpodautoscalers", "autoscaling/v2", false},
	{"PodDisruptionBudget", "poddisruptionbudgets", "policy/v1", false},
	{"Ingress", "ingresses", "networking.k8s.io/v1", false},
}

var nsGVR = schema.GroupVersionResource{Version: "v1", Resource: "namespaces"}

// place is the position of a kind in the apply order, or -1.
func place(name string) int {
	return slices.IndexFunc(kinds, func(k kind) bool { return k.name == name })
}

func (k kind) gvr() schema.GroupVersionResource {
	return schema.FromAPIVersionAndKind(k.apiVersion, k.name).GroupVersion().WithResource(k.resource)
}

// IsWorkload reports whether objects of the kind run pods.
func IsWorkload(name string) bool {
	i := place(name)
	return i >= 0 && kinds[i].workload
}

// Allowed is the K8S-021 check on kind and API group: a Knative Service is not a core Service.
func Allowed(o rt.Object) bool {
	i := place(Kind(o))
	got, err := schema.ParseGroupVersion(Str(o, "apiVersion"))
	return i >= 0 && err == nil && got.Group == kinds[i].gvr().Group
}

// gvrOf is the resource an object is written to, in the API version it was written for.
func gvrOf(o rt.Object) (schema.GroupVersionResource, error) {
	version := Str(o, "apiVersion")
	if !Allowed(o) {
		return schema.GroupVersionResource{}, &rt.Error{Code: "invalid_manifests", Detail: "kind " + Kind(o) + " (" + version + ") is not allowed"}
	}
	gv, err := schema.ParseGroupVersion(version)
	if err != nil {
		return schema.GroupVersionResource{}, &rt.Error{Code: "invalid_manifests", Detail: "bad apiVersion " + version}
	}
	return gv.WithResource(kinds[place(Kind(o))].resource), nil
}

// ordered returns the objects in apply order.
func ordered(objs []rt.Object) []rt.Object {
	out := slices.Clone(objs)
	slices.SortStableFunc(out, func(a, b rt.Object) int { return place(Kind(a)) - place(Kind(b)) })
	return out
}
