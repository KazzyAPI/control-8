// Package kubernetes is the Kubernetes runtime. Parsing and rendering talk to no cluster; every cluster write is in Driver (K8S-000).
package kubernetes

import (
	"strconv"

	"github.com/KazzyAPI/control-8/internal/image"
	rt "github.com/KazzyAPI/control-8/internal/runtime"
)

// The labels Control 8 finds its objects by (K8S-024).
const (
	stackLabel     = "control-8/stack"
	revisionLabel  = "control-8/revision"
	managedLabel   = "control-8/managed"
	managedByLabel = "app.kubernetes.io/managed-by"
)

// Render turns parsed manifests into what is applied: server fields go, the namespace is set, and objects and pod templates get the
// K8S-024 labels. The revision label is only on the object, so a revision without a real change restarts nothing. Selectors are never
// touched. The objects are changed in place.
func Render(objs []rt.Object, stackID, ns string, rev int, profile string) ([]rt.Object, []Ref) {
	base := map[string]string{managedByLabel: "control-8", managedLabel: "true", stackLabel: stackID, "control-8/namespace": ns,
		"control-8/safety-profile": profile}
	inventory := []Ref{}
	for _, o := range objs {
		delete(o, "status")
		meta := sub(o, "metadata")
		for _, k := range []string{"managedFields", "resourceVersion", "uid", "creationTimestamp"} {
			delete(meta, k)
		}
		meta["namespace"] = ns
		setLabels(meta, base)
		setLabels(meta, map[string]string{revisionLabel: strconv.Itoa(rev)})
		if t := PodTemplate(o); t != nil {
			setLabels(sub(t, "metadata"), base)
		}
		inventory = append(inventory, refOf(o))
	}
	return objs, inventory
}

func setLabels(meta rt.Object, labels map[string]string) {
	l := sub(meta, "labels")
	for k, v := range labels {
		l[k] = v
	}
}

// databaseImages is Parachute's POL-003 list (04, database auto-detect): the last part of the image name.
var databaseImages = map[string]bool{"postgres": true, "postgresql": true, "postgis": true, "timescaledb": true, "mysql": true,
	"mariadb": true, "percona-server": true, "mongo": true, "mongodb": true, "redis": true, "valkey": true, "influxdb": true,
	"elasticsearch": true, "opensearch": true, "cassandra": true, "couchdb": true, "clickhouse-server": true, "neo4j": true}

// DetectDatabases returns the workloads with a container that runs a known database.
func DetectDatabases(objs []rt.Object) (out []string) {
	for _, o := range objs {
		for _, c := range Containers(o) {
			if databaseImages[image.Parse(Str(c, "image")).Short()] {
				out = append(out, Name(o))
				break
			}
		}
	}
	return out
}
