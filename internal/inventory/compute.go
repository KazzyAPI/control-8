// Package inventory turns informer caches into service rows, drift and stack health (K8S-061, K8S-062, K8S-065).
package inventory

import (
	"slices"
	"strconv"
	"strings"

	"github.com/KazzyAPI/control-8/internal/image"
	rt "github.com/KazzyAPI/control-8/internal/runtime"
	k8s "github.com/KazzyAPI/control-8/internal/runtime/kubernetes"
	"github.com/KazzyAPI/control-8/internal/store"
)

// Input is everything Compute needs. Inventory, Rendered, Revision and Databases describe the desired revision (K8S-026); Cached is the
// workloads and pods that the informers hold.
type Input struct {
	Inventory                        []k8s.Ref
	Rendered                         []rt.Object
	Revision                         int
	Databases                        []string
	Frozen, Unreachable, Progressing bool
	Cached                           []rt.Object
}

// Container is one container of a workload.
type Container struct {
	Name  string `json:"name"`
	Image string `json:"image"`
}

// Service is one workload as it runs, the Service of the API (03).
type Service struct {
	Name       string      `json:"name"`
	Kind       string      `json:"kind"`
	State      string      `json:"state"`
	Health     string      `json:"health"`
	Desired    int         `json:"desired_replicas"`
	Ready      int         `json:"ready_replicas"`
	ImageRef   *string     `json:"image_ref"`
	ImageID    *string     `json:"image_id"`
	IsDatabase bool        `json:"is_database"`
	Containers []Container `json:"containers"`
}

// Drift is one difference between the desired revision and the cluster, the DriftItem of the API (03). Service is Kind/name.
type Drift struct {
	Kind     string  `json:"kind"`
	Service  string  `json:"service"`
	Expected *string `json:"expected"`
	Actual   *string `json:"actual"`
	Message  string  `json:"message"`
}

// Result is the observed state of one stack.
type Result struct {
	Services []Service
	Drift    []Drift
	Health   string
}

// mainContainers leaves out init and ephemeral containers.
func mainContainers(o rt.Object) []Container {
	out := []Container{}
	for _, c := range k8s.List(k8s.PodSpec(o), "containers") {
		out = append(out, Container{Name: k8s.Str(c, "name"), Image: k8s.Str(c, "image")})
	}
	return out
}

// replicas returns the desired and ready counts of a workload; a CronJob has none.
func replicas(o rt.Object) (desired, ready int) {
	switch k8s.Kind(o) {
	case "Deployment", "StatefulSet":
		return k8s.Int(o, 1, "spec", "replicas"), k8s.Int(o, 0, "status", "readyReplicas")
	case "DaemonSet":
		return k8s.Int(o, 0, "status", "desiredNumberScheduled"), k8s.Int(o, 0, "status", "numberReady")
	case "Job":
		return k8s.Int(o, 1, "spec", "completions"), k8s.Int(o, 0, "status", "succeeded")
	}
	return 0, 0
}

func podReady(p rt.Object) bool {
	return slices.ContainsFunc(k8s.List(p, "status", "conditions"), func(c rt.Object) bool {
		return k8s.Str(c, "type") == "Ready" && k8s.Str(c, "status") == "True"
	})
}

// imageID is what the first container runs in a ready pod that the workload selects.
func imageID(w rt.Object, pods []rt.Object) string {
	selector := k8s.Map(w, "spec", "selector", "matchLabels")
	if len(selector) == 0 {
		return ""
	}
	for _, p := range pods {
		selected := true
		for k, v := range selector {
			selected = selected && k8s.Label(p, k) == v
		}
		if cs := k8s.List(p, "status", "containerStatuses"); selected && podReady(p) && len(cs) > 0 {
			return k8s.Str(cs[0], "imageID")
		}
	}
	return ""
}

// Compute works out the services, the drift and the health of one stack from cached objects; it never touches a cluster (K8S-062).
func Compute(in Input) Result {
	wanted, rendered, live := map[string]bool{}, map[string]rt.Object{}, map[string]rt.Object{}
	var names []string
	var pods []rt.Object
	for _, r := range in.Inventory {
		if k8s.IsWorkload(r.Kind) {
			wanted[r.Kind+"/"+r.Name] = true
			names = append(names, r.Kind+"/"+r.Name)
		}
	}
	for _, o := range in.Rendered {
		rendered[k8s.Name(o)] = o
	}
	for _, o := range in.Cached {
		if k8s.Kind(o) == "Pod" {
			pods = append(pods, o)
			continue
		}
		live[k8s.Name(o)] = o
		names = append(names, k8s.Name(o))
	}
	slices.Sort(names)

	r := Result{Services: []Service{}, Drift: []Drift{}}
	notReady := false
	for _, n := range slices.Compact(names) {
		s := observe(n, live[n], pods)
		s.IsDatabase = slices.Contains(in.Databases, n)
		r.Services = append(r.Services, s)
		notReady = notReady || s.State == "degraded" || s.State == "progressing"
		switch {
		case live[n] == nil:
			r.Drift = append(r.Drift, Drift{Kind: "service_missing", Service: n, Message: n + " is in the revision but not in the cluster"})
		case !wanted[n]:
			r.Drift = append(r.Drift, Drift{Kind: "service_extra", Service: n, Message: n + " is labelled for this stack but not in the revision"})
		default:
			r.Drift = append(r.Drift, drift(n, s.Containers, rendered[n], live[n], in.Revision)...)
		}
	}
	r.Health = health(in, notReady, len(r.Drift) > 0)
	return r
}

// observe describes one workload; o is nil when the cluster does not have it. A workload that is short of replicas is progressing while
// its controller still has work to do, and degraded after that.
func observe(name string, o rt.Object, pods []rt.Object) Service {
	kind, _, _ := strings.Cut(name, "/")
	s := Service{Name: name, Kind: kind, State: "missing", Health: "none", Containers: []Container{}}
	if o == nil {
		return s
	}
	s.State, s.Health = "running", "healthy"
	s.Desired, s.Ready = replicas(o)
	s.Containers = mainContainers(o)
	if len(s.Containers) > 0 {
		s.ImageRef = store.Null(s.Containers[0].Image)
	}
	s.ImageID = store.Null(imageID(o, pods))
	if s.Ready < s.Desired {
		s.State, s.Health = "degraded", "unhealthy"
		if k8s.Int(o, 0, "status", "observedGeneration") < k8s.Int(o, 0, "metadata", "generation") ||
			kind != "DaemonSet" && k8s.Int(o, s.Desired, "status", "updatedReplicas") < s.Desired {
			s.State, s.Health = "progressing", "starting"
		}
	}
	return s
}

// drift compares one workload with its revision. Images are compared without their digest (K8S-062).
func drift(name string, running []Container, rendered, live rt.Object, revision int) (out []Drift) {
	for _, c := range running {
		for _, want := range mainContainers(rendered) {
			if want.Name == c.Name && image.Parse(want.Image).Tagged() != image.Parse(c.Image).Tagged() {
				out = append(out, Drift{Kind: "image_mismatch", Service: name, Expected: store.Null(want.Image), Actual: store.Null(c.Image),
					Message: name + " container " + c.Name + " runs a different image"})
			}
		}
	}
	want, got := strconv.Itoa(revision), k8s.Label(live, "control-8/revision")
	if revision > 0 && got != want {
		out = append(out, Drift{Kind: "label_mismatch", Service: name, Expected: &want, Actual: store.Null(got),
			Message: name + " control-8/revision label is not the desired revision"})
	}
	return out
}

// health picks the most telling state: unknown, frozen, progressing, degraded, drifted, healthy, in that order (03).
func health(in Input, notReady, drifted bool) string {
	switch {
	case in.Unreachable:
		return "unknown"
	case in.Frozen:
		return "frozen"
	case in.Progressing:
		return "progressing"
	case notReady:
		return "degraded"
	case drifted:
		return "drifted"
	}
	return "healthy"
}
