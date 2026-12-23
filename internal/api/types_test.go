package api

import (
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/KazzyAPI/control-8/internal/audit"
	"github.com/KazzyAPI/control-8/internal/inventory"
	"github.com/KazzyAPI/control-8/internal/policy"
	"github.com/KazzyAPI/control-8/internal/targets"
)

// contract compares Go types with the schemas of openapi.yaml.
type contract struct {
	t       *testing.T
	schemas map[string]any
}

// resolve follows a reference, adds the required list of an allOf, and takes "or null" apart: a list of types with null in it, or a
// oneOf with null.
func (c contract) resolve(node map[string]any) (schema map[string]any, nullable bool) {
	if ref, ok := node["$ref"].(string); ok {
		return c.resolve(c.schemas[ref[strings.LastIndex(ref, "/")+1:]].(map[string]any))
	}
	if all, ok := node["allOf"].([]any); ok {
		base, _ := c.resolve(all[0].(map[string]any))
		schema = maps.Clone(base)
		schema["required"] = node["required"]
		return schema, false
	}
	if either, ok := node["oneOf"].([]any); ok {
		for _, one := range either {
			if one := one.(map[string]any); one["type"] == "null" {
				nullable = true
			} else {
				schema, _ = c.resolve(one)
			}
		}
		return schema, nullable
	}
	if list, ok := node["type"].([]any); ok {
		schema = maps.Clone(node)
		for _, one := range list {
			if one == "null" {
				nullable = true
			} else {
				schema["type"] = one
			}
		}
		return schema, nullable
	}
	return node, false
}

// field is one property as Go writes it.
type field struct {
	kind     reflect.Type
	optional bool
}

// fields lists the JSON properties of a struct, those of embedded structs included.
func fields(t reflect.Type) map[string]field {
	out := map[string]field{}
	for i := range t.NumField() {
		f := t.Field(i)
		tag, tagged := f.Tag.Lookup("json")
		name, options, _ := strings.Cut(tag, ",")
		switch {
		case f.Anonymous && !tagged:
			for name, inner := range fields(f.Type) {
				out[name] = inner
			}
		case f.IsExported() && name != "-":
			out[name] = field{f.Type, strings.Contains(options, "omitempty")}
		}
	}
	return out
}

var jsonTypes = map[reflect.Kind]string{reflect.String: "string", reflect.Bool: "boolean", reflect.Int: "integer", reflect.Int64: "integer", reflect.Uint64: "integer",
	reflect.Slice: "array", reflect.Struct: "object", reflect.Map: "object"}

// compare reports every difference between what Go writes and what the contract promises. A pointer has to be nullable, a list may be.
// Properties of the contract that are not built yet carry x-milestone.
func (c contract) compare(at string, t reflect.Type, node map[string]any) {
	schema, nullable := c.resolve(node)
	pointer := t.Kind() == reflect.Pointer
	if pointer {
		t = t.Elem()
	}
	if t.Kind() == reflect.Interface || strings.HasPrefix(t.PkgPath(), "encoding/json") || t.PkgPath() == "time" {
		return
	}
	if pointer != nullable && t.Kind() != reflect.Slice {
		c.t.Errorf("%s: nullable is %t in Go and %t in the contract", at, pointer, nullable)
	}
	if want := jsonTypes[t.Kind()]; schema["type"] != want {
		c.t.Errorf("%s: %v in the contract, %s in Go", at, schema["type"], want)
		return
	}
	switch t.Kind() {
	case reflect.Slice:
		if items, ok := schema["items"].(map[string]any); ok {
			c.compare(at+"[]", t.Elem(), items)
		} else {
			c.t.Errorf("%s: the contract does not say what is in the list", at)
		}
	case reflect.Struct:
		c.object(at, t, schema)
	}
}

func (c contract) object(at string, t reflect.Type, schema map[string]any) {
	have := fields(t)
	properties, _ := schema["properties"].(map[string]any)
	if properties == nil {
		c.t.Errorf("%s: the contract lists no properties", at)
		return
	}
	required := fmt.Sprint(schema["required"])
	always, _ := schema["required"].([]any)
	for name, f := range have {
		property, ok := properties[name].(map[string]any)
		if !ok {
			c.t.Errorf("%s.%s is not in the contract", at, name)
			continue
		}
		if slices.Contains(always, any(name)) == f.optional {
			c.t.Errorf("%s.%s: optional is %t in Go, required in the contract is %s", at, name, f.optional, required)
		}
		if f.optional && f.kind.Kind() == reflect.Pointer {
			f.kind = f.kind.Elem()
			property, _ = c.resolve(property)
		}
		c.compare(at+"."+name, f.kind, property)
	}
	for name, property := range properties {
		if _, ok := have[name]; !ok && property.(map[string]any)["x-milestone"] == nil {
			c.t.Errorf("%s.%s is in the contract only; mark it with x-milestone or build it", at, name)
		}
	}
}

// reference points to a shared part of the contract.
type reference struct {
	To string `json:"$ref"`
}

// readOperation is what a test needs to know about a GET of the contract.
type readOperation struct {
	Milestone  string      `json:"x-milestone"`
	Parameters []reference `json:"parameters"`
	Responses  map[string]struct {
		Content map[string]struct {
			Schema reference `json:"schema"`
		} `json:"content"`
	} `json:"responses"`
}

type contractFile struct {
	Paths map[string]struct {
		Get *readOperation `json:"get"`
	} `json:"paths"`
	Components struct {
		Schemas map[string]any `json:"schemas"`
	} `json:"components"`
}

func readContract(t *testing.T) (doc contractFile) {
	t.Helper()
	raw, err := os.ReadFile("../../docs/specs/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

// API-006: every list that can have a next page says how to ask for it. Without that, a generated client can only show the first page.
// Three short lists always come whole.
func TestAPI006_ListsCanBePaged(t *testing.T) {
	whole := []string{"/targets", "/access-requests/mine", "/products/{product}/access-requests"}
	lists := 0
	for path, item := range readContract(t).Paths {
		if item.Get == nil || item.Get.Milestone != "" {
			continue
		}
		if !strings.HasSuffix(item.Get.Responses["200"].Content["application/json"].Schema.To, "List") || slices.Contains(whole, path) {
			continue
		}
		lists++
		for _, name := range []string{"limit", "cursor"} {
			if !slices.Contains(item.Get.Parameters, reference{"#/components/parameters/" + name}) {
				t.Errorf("GET %s has no %s parameter", path, name)
			}
		}
	}
	if lists < 10 {
		t.Fatalf("only %d lists found", lists)
	}
}

// API-002: the answers have the properties, types and nulls that openapi.yaml promises, so the client generated from it can be trusted.
func TestAPI002_TypesMatchTheContract(t *testing.T) {
	doc := readContract(t)
	c := contract{t, doc.Components.Schemas}
	for name, v := range map[string]any{
		"Problem": Problem{}, "ReleaseCheck": Check{}, "Release": Release{}, "GitState": GitState{}, "GitStatus": GitStatus{}, "Violation": policy.Violation{},
		"SignInOptions": SignInOptions{}, "Principal": Me{}, "Target": targets.Target{}, "TargetList": Items[targets.Target]{}, "Namespace": Namespace{}, "NamespaceList": List[Namespace]{},
		"Asset": Asset{}, "AssetList": List[Asset]{}, "Stack": Stack{}, "StackList": List[Stack]{}, "DriftItem": inventory.Drift{}, "Service": inventory.Service{},
		"Revision": Revision{}, "RevisionList": List[Revision]{}, "PolicyResult": policy.Result{}, "PolicyRules": policy.Rules{}, "RolloutStatus": Rollout{},
		"Deployment": Deployment{}, "DeploymentList": List[Deployment]{}, "AccessGrant": Grant{}, "AccessGrantList": List[Grant]{},
		"RoleBinding": Binding{}, "Token": Token{}, "AuditEvent": audit.Record{}, "AuditList": List[audit.Record]{}, "Product": Product{}, "ProductList": List[Product]{},
		"Environment": Environment{}, "ProductOverview": Overview{}, "User": User{}, "ProductMember": Member{},
		"AccessRequest": AccessRequest{}, "AccessRequestList": List[AccessRequest]{},
	} {
		c.compare(name, reflect.TypeOf(v), doc.Components.Schemas[name].(map[string]any))
	}
}
