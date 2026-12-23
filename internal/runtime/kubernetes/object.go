package kubernetes

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"sigs.k8s.io/yaml"

	rt "github.com/KazzyAPI/control-8/internal/runtime"
)

// Ref is one inventory entry (K8S-026).
type Ref struct {
	Group string `json:"group"`
	Kind  string `json:"kind"`
	Name  string `json:"name"`
}

// Dig walks nested maps; nil when a step is missing.
func Dig(v any, keys ...string) any {
	for _, k := range keys {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}

// Str is the text at a path, or "".
func Str(v any, keys ...string) string {
	s, _ := Dig(v, keys...).(string)
	return s
}

// Int is the whole number at a path, or def. Numbers arrive as int64 from the cluster and as float64 from JSON.
func Int(v any, def int, keys ...string) int {
	switch n := Dig(v, keys...).(type) {
	case int64:
		return int(n)
	case int:
		return n
	case float64:
		return int(n)
	}
	return def
}

// Map is the nested object at a path, or nil.
func Map(v any, keys ...string) rt.Object {
	m, _ := Dig(v, keys...).(map[string]any)
	return m
}

// List is the objects of the list at a path; entries of another type are left out.
func List(v any, keys ...string) []rt.Object {
	l, _ := Dig(v, keys...).([]any)
	out := make([]rt.Object, 0, len(l))
	for _, e := range l {
		if m, ok := e.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// Kind is the object's kind, or "".
func Kind(o rt.Object) string { return Str(o, "kind") }

// Name is Kind/name, the way violations, services and database_services name an object.
func Name(o rt.Object) string { return Kind(o) + "/" + Str(o, "metadata", "name") }

// Label is the value of one label, or "".
func Label(o rt.Object, key string) string { return Str(o, "metadata", "labels", key) }

func refOf(o rt.Object) Ref {
	group, _, ok := strings.Cut(Str(o, "apiVersion"), "/")
	if !ok {
		group = ""
	}
	return Ref{Group: group, Kind: Kind(o), Name: Str(o, "metadata", "name")}
}

var docSep = regexp.MustCompile(`(?m)^---[ \t]*\r?$`)

// Parse splits multi-document YAML into objects (K8S-020). An error names the document it is in.
func Parse(manifests string) ([]rt.Object, error) {
	var out []rt.Object
	seen := map[Ref]bool{}
	for i, doc := range docSep.Split(manifests, -1) {
		var o rt.Object
		if err := yaml.Unmarshal([]byte(doc), &o); err != nil {
			return nil, fmt.Errorf("document %d: %w", i+1, err)
		}
		if len(o) == 0 {
			return nil, fmt.Errorf("document %d: empty", i+1)
		}
		r := refOf(o)
		switch {
		case Str(o, "apiVersion") == "" || r.Kind == "" || r.Name == "":
			return nil, fmt.Errorf("document %d: apiVersion, kind and metadata.name are required", i+1)
		case r.Kind == "List":
			return nil, fmt.Errorf("document %d: kind List is not supported", i+1)
		case seen[r]:
			return nil, fmt.Errorf("document %d: duplicate %s/%s", i+1, r.Kind, r.Name)
		}
		seen[r] = true
		out = append(out, o)
	}
	return out, nil
}

// YAML is the reverse of Parse.
func YAML(objs []rt.Object) (string, error) {
	docs := make([]string, len(objs))
	for i, o := range objs {
		b, err := yaml.Marshal(o)
		if err != nil {
			return "", fmt.Errorf("%s: %w", Name(o), err)
		}
		docs[i] = string(b)
	}
	return strings.Join(docs, "---\n"), nil
}

// PodTemplate is the pod template of a workload, or nil.
func PodTemplate(o rt.Object) rt.Object {
	switch {
	case Kind(o) == "CronJob":
		return Map(o, "spec", "jobTemplate", "spec", "template")
	case IsWorkload(Kind(o)):
		return Map(o, "spec", "template")
	}
	return nil
}

// PodSpec is the pod spec of a workload, or nil.
func PodSpec(o rt.Object) rt.Object { return Map(PodTemplate(o), "spec") }

// Containers lists every container of a workload: the normal ones first, then the init and the ephemeral ones.
func Containers(o rt.Object) []rt.Object {
	spec := PodSpec(o)
	return slices.Concat(List(spec, "containers"), List(spec, "initContainers"), List(spec, "ephemeralContainers"))
}

// sub returns o[k] as an object and creates it when it is absent.
func sub(o rt.Object, k string) rt.Object {
	m, ok := o[k].(map[string]any)
	if !ok {
		m = rt.Object{}
		o[k] = m
	}
	return m
}
