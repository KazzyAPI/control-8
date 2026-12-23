package kubernetes

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	rt "github.com/KazzyAPI/control-8/internal/runtime"
)

const (
	// BadPodAfter is how long a pod may sit in a failing waiting state before the rollout is unhealthy (08).
	BadPodAfter = 60 * time.Second
	// SteadyAfter is how long the containers of a workload have to run before it counts as healthy (D-182). Without a readiness probe,
	// Kubernetes calls a container ready the moment it starts, also one that crashes a second later.
	SteadyAfter = 10 * time.Second
)

// WorkloadHealth is one entry of deployment.rollout.workloads (02). Failed means it cannot recover by waiting.
type WorkloadHealth struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Desired   int    `json:"desired"`
	Updated   int    `json:"updated"`
	Ready     int    `json:"ready"`
	Available int    `json:"available"`
	Reason    string `json:"reason"`
	Healthy   bool   `json:"-"`
	Failed    bool   `json:"-"`
}

// String names the workload and says what is wrong with it.
func (w WorkloadHealth) String() string { return w.Kind + "/" + w.Name + ": " + w.Reason }

// HealthResult is Healthy when every workload of the revision is. Failed is the first workload that cannot recover.
type HealthResult struct {
	Workloads []WorkloadHealth
	Healthy   bool
	Failed    *WorkloadHealth
}

// condition returns the status and the reason of one status condition.
func condition(o rt.Object, typ string) (status, reason string) {
	for _, c := range List(o, "status", "conditions") {
		if Str(c, "type") == typ {
			return Str(c, "status"), Str(c, "reason")
		}
	}
	return "", ""
}

var badWaiting = map[string]bool{"CrashLoopBackOff": true, "ImagePullBackOff": true, "ErrImagePull": true}

// podFailure returns why a pod created at or after since is stuck: one of its containers, init containers included, has been failing to
// start for longer than BadPodAfter, measured from the start of the pod (D-80).
func podFailure(p rt.Object, since, now time.Time) string {
	created, err := time.Parse(time.RFC3339, Str(p, "metadata", "creationTimestamp"))
	if err != nil || created.Before(since) {
		return ""
	}
	start, err := time.Parse(time.RFC3339, Str(p, "status", "startTime"))
	if err != nil {
		start = created
	}
	if now.Sub(start) <= BadPodAfter {
		return ""
	}
	for _, list := range []string{"initContainerStatuses", "containerStatuses"} {
		for _, c := range List(p, "status", list) {
			if r := Str(c, "state", "waiting", "reason"); badWaiting[r] {
				return fmt.Sprintf("pod %s: %s", Str(p, "metadata", "name"), r)
			}
		}
	}
	return ""
}

// unsteady returns why a pod does not count yet: a container of it does not run, or only just started. A pod that has ended or is on its
// way out does not matter.
func unsteady(p rt.Object, now time.Time) string {
	if phase := Str(p, "status", "phase"); phase == "Failed" || phase == "Succeeded" || Str(p, "metadata", "deletionTimestamp") != "" {
		return ""
	}
	containers := List(p, "status", "containerStatuses")
	if len(containers) == 0 {
		return "pod " + Str(p, "metadata", "name") + " has not started"
	}
	for _, c := range containers {
		started, err := time.Parse(time.RFC3339, Str(c, "state", "running", "startedAt"))
		if err != nil {
			return fmt.Sprintf("pod %s: %s is not running", Str(p, "metadata", "name"), Str(c, "name"))
		}
		if now.Sub(started) < SteadyAfter {
			return fmt.Sprintf("started, and healthy once it has run for %s", SteadyAfter)
		}
	}
	return ""
}

// ownedBy reports whether a pod belongs to the workload. The pods of a Deployment belong to a ReplicaSet named <deployment>-<hash>.
func ownedBy(p rt.Object, kind, name string) bool {
	for _, r := range List(p, "metadata", "ownerReferences") {
		owner, ownerKind := Str(r, "name"), Str(r, "kind")
		if kind == "Deployment" && ownerKind == "ReplicaSet" {
			if i := strings.LastIndex(owner, "-"); i > 0 && owner[:i] == name {
				return true
			}
		} else if ownerKind == kind && owner == name {
			return true
		}
	}
	return false
}

// Health judges a rollout from cached objects only (K8S-063, 08). plan is the revision's rendered objects, cached the workloads and
// pods of the stack, and since is when the apply began. A cached workload that does not carry revision rev yet is not healthy. Kinds
// that run no lasting pods have nothing to wait for.
func Health(plan, cached []rt.Object, rev int, since, now time.Time) HealthResult {
	res := HealthResult{Healthy: true}
	for _, want := range plan {
		if !IsWorkload(Kind(want)) || Kind(want) == "CronJob" {
			continue
		}
		w := workloadHealth(want, cached, rev, since, now)
		res.Healthy = res.Healthy && w.Healthy
		res.Workloads = append(res.Workloads, w)
		if w.Failed && res.Failed == nil {
			res.Failed = &w
		}
	}
	return res
}

func workloadHealth(want rt.Object, cached []rt.Object, rev int, since, now time.Time) WorkloadHealth {
	w := WorkloadHealth{Kind: Kind(want), Name: Str(want, "metadata", "name")}
	var o rt.Object
	for _, c := range cached {
		if Name(c) == Name(want) {
			o = c
		}
	}
	switch {
	case o == nil:
		w.Reason = "not observed yet"
		return w
	case Label(o, revisionLabel) != strconv.Itoa(rev):
		w.Reason = "waiting for revision to be observed"
	default:
		w.judge(o)
	}
	if w.Failed || w.Healthy && w.Kind == "Job" {
		return w
	}
	for _, p := range cached {
		if Kind(p) != "Pod" || !ownedBy(p, w.Kind, w.Name) {
			continue
		}
		if w.Healthy {
			w.Reason = unsteady(p, now)
			w.Healthy = w.Reason == ""
		} else if why := podFailure(p, since, now); why != "" {
			w.Reason, w.Failed = why, true
			break
		}
	}
	return w
}

// judge reads the counts and the verdict from the workload's own status.
func (w *WorkloadHealth) judge(o rt.Object) {
	status := func(key string) int { return Int(o, 0, "status", key) }
	observed := status("observedGeneration") >= Int(o, 0, "metadata", "generation")
	switch w.Kind {
	case "Deployment":
		w.Desired = Int(o, 1, "spec", "replicas")
		w.Updated, w.Ready, w.Available = status("updatedReplicas"), status("readyReplicas"), status("availableReplicas")
		if st, r := condition(o, "Progressing"); st == "False" && r == "ProgressDeadlineExceeded" {
			w.Failed, w.Reason = true, r
			return
		}
		w.Healthy = observed && w.Updated == w.Desired && w.Available == w.Desired && status("replicas") == w.Updated
	case "StatefulSet":
		w.Desired = Int(o, 1, "spec", "replicas")
		w.Updated, w.Ready, w.Available = status("updatedReplicas"), status("readyReplicas"), status("availableReplicas")
		rolled := w.Updated == w.Desired && Str(o, "status", "currentRevision") == Str(o, "status", "updateRevision")
		w.Healthy = observed && w.Ready == w.Desired && (rolled || Str(o, "spec", "updateStrategy", "type") == "OnDelete")
	case "DaemonSet":
		w.Desired = status("desiredNumberScheduled")
		w.Updated, w.Ready, w.Available = status("updatedNumberScheduled"), status("numberReady"), status("numberAvailable")
		w.Healthy = observed && w.Updated == w.Desired && w.Available == w.Desired
	case "Job":
		w.Desired = Int(o, 1, "spec", "completions")
		w.Updated, w.Ready, w.Available = status("active"), status("succeeded"), status("succeeded")
		if st, r := condition(o, "Failed"); st == "True" {
			w.Failed, w.Reason = true, "job failed: "+r
			return
		}
		complete, _ := condition(o, "Complete")
		w.Healthy = complete == "True"
	}
	if !w.Healthy {
		w.Reason = fmt.Sprintf("%d/%d updated, %d/%d available", w.Updated, w.Desired, w.Available, w.Desired)
	}
}
