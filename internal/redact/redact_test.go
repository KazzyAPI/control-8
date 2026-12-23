package redact

import (
	"encoding/json"
	"strings"
	"testing"

	k8s "github.com/KazzyAPI/control-8/internal/runtime/kubernetes"
)

const doc = `# a comment
apiVersion: apps/v1
kind: Deployment
metadata: {name: web}
spec:
  template:
    spec:
      containers:
      - name: c
        image: ghcr.io/acme/web:1@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
        args: [--db-password=canary-arg, --token, canary-next, --port=80]
        env:
        - {name: DB_PASSWORD, value: canary-pw}
        - {name: API_URL, value: "https://bob:canary-url@db.test/x"}
        - {name: LOG_LEVEL, value: info}
        - {name: FROM_REF, valueFrom: {secretKeyRef: {name: s, key: password}}}
---
apiVersion: v1
kind: ConfigMap
metadata: {name: cfg}
data: {apiToken: canary-cm, color: blue}
`

// RED-004..RED-007, RED-009: values are hidden, references and ordinary values are not, and an edit gets the originals back.
func TestManifestRoundTrip(t *testing.T) {
	red := Manifests(doc)
	if strings.Contains(red, "canary") || !strings.Contains(red, "info") || !strings.Contains(red, "blue") || !strings.Contains(red, "secretKeyRef") || !strings.Contains(red, "sha256:0123") || !strings.Contains(red, "--port=80") {
		t.Fatalf("redacted:\n%s", red)
	}
	back, err := Restore(strings.Replace(red, "web:1@", "web:2@", 1), doc)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"--db-password=canary-arg", "canary-next", "canary-pw", "canary-url", "canary-cm", "web:2@"} {
		if !strings.Contains(back, c) {
			t.Errorf("%s lost in\n%s", c, back)
		}
	}
	if _, err := Restore(strings.Replace(red, "DB_PASSWORD", "LOG_IT", 1), doc); err != ErrUnresolved {
		t.Errorf("a hidden value moved to another name: %v", err)
	}
	if plain := strings.Split(doc, "---")[0][:12]; Manifests("# a comment\napiVersion: v1\nkind: Service\nmetadata: {name: s}\n")[:12] != plain {
		t.Error("a manifest with nothing to hide should stay as written")
	}
	if got := Changed(doc, strings.Replace(doc, "canary-pw", "other", 1)); len(got) != 1 || !strings.HasSuffix(got[0], "/env/DB_PASSWORD") {
		t.Errorf("changed = %v", got)
	}
}

// RED-005, RED-020
func TestText(t *testing.T) {
	for _, s := range []string{"pull https://bob:canary@reg.test/v2", "password=canary", `{"token":"canary"}`, "key -----BEGIN RSA canary", "Bearer canarycanarycanary1", "ghp_canarycanarycanary1"} {
		if got := Text(s); strings.Contains(got, "canary") {
			t.Errorf("%q -> %q", s, got)
		}
	}
	in, _ := json.Marshal(map[string]string{"a": "-----BEGIN KEY\n\"canary\"\n", "b": "ghp_canarycanarycanary1", "c": "kept"})
	out := JSON(in)
	var m map[string]string
	if err := json.Unmarshal(out, &m); err != nil || strings.Contains(string(out), "canary") || m["c"] != "kept" {
		t.Errorf("%v %s", err, out)
	}
}

// RED-030: whatever is classified sensitive never survives Objects.
func FuzzEnv(f *testing.F) {
	f.Add("DB_PASSWORD", "hunter22")
	f.Add("URL", "postgres://a:b@c/d")
	f.Fuzz(func(t *testing.T, name, value string) {
		objs := []map[string]any{{"kind": "Pod", "metadata": map[string]any{"name": "p"}, "env": []any{map[string]any{"name": name, "value": value}}}}
		sens := value != "" && (SensitiveName(name) || SensitiveValue(value))
		Objects(objs)
		got := k8s.Dig(objs[0]["env"].([]any)[0], "value")
		if sens && got != Hidden {
			t.Fatalf("%q=%q shown as %v", name, value, got)
		}
	})
}
