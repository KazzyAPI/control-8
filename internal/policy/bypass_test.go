package policy

import (
	"strings"
	"testing"

	k8s "github.com/KazzyAPI/control-8/internal/runtime/kubernetes"
)

// POL-R1, POL-R7, POL-R12: shapes that used to slip past the checks.
func TestPolicyBypasses(t *testing.T) {
	const dep = "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: x}\nspec:\n  template:\n    spec:\n      containers:\n      - name: c\n        image: IMG\n        securityContext: SC\n"
	mk := func(img, sc string) string { return strings.NewReplacer("IMG", img, "SC", sc).Replace(dep) }
	pod := func(extra string) string { return mk("ghcr.io/acme/x:1", "{}") + extra }
	for _, c := range []struct{ name, manifest, rule string }{
		{"registry look-alike org", mk("ghcr.io/acme-evil/x:1", "{}"), "registry_not_allowed"},
		{"registry look-alike host", mk("ghcr.io.evil.test/x:1", "{}"), "registry_not_allowed"},
		{"lowercase capability", mk("ghcr.io/acme/x:1", "{capabilities: {add: [sys_admin]}}"), "privileged_not_allowed"},
		{"CAP_ prefixed capability", mk("ghcr.io/acme/x:1", "{capabilities: {add: [CAP_SYS_ADMIN]}}"), "privileged_not_allowed"},
		{"kernel module capability", mk("ghcr.io/acme/x:1", "{capabilities: {add: [SYS_MODULE]}}"), "privileged_not_allowed"},
		{"unmasked proc", mk("ghcr.io/acme/x:1", "{procMount: Unmasked}"), "privileged_not_allowed"},
		{"unconfined seccomp", mk("ghcr.io/acme/x:1", "{seccompProfile: {type: Unconfined}}"), "privileged_not_allowed"},
		{"allowed kind name from another API group", "apiVersion: serving.knative.dev/v1\nkind: Service\nmetadata: {name: x}\nspec: {}\n", "kind_not_allowed"},
		{"SELinux type that leaves the sandbox", mk("ghcr.io/acme/x:1", "{seLinuxOptions: {type: spc_t}}"), "privileged_not_allowed"},
		{"SELinux user", mk("ghcr.io/acme/x:1", "{seLinuxOptions: {user: system_u}}"), "privileged_not_allowed"},
		{"SELinux container type is fine", mk("ghcr.io/acme/x:1", "{seLinuxOptions: {type: container_t, level: 's0:c1,c2'}}"), ""},
		{"kernel setting of the whole node", pod("      securityContext: {sysctls: [{name: kernel.msgmax, value: '1'}]}\n"), "privileged_not_allowed"},
		{"kernel setting of the pod is fine", pod("      securityContext: {sysctls: [{name: net.ipv4.tcp_syncookies, value: '1'}]}\n"), ""},
		{"AppArmor switched off by annotation", strings.Replace(mk("ghcr.io/acme/x:1", "{}"), "    spec:\n", "    metadata: {annotations: {container.apparmor.security.beta.kubernetes.io/c: unconfined}}\n    spec:\n", 1), "privileged_not_allowed"},
		{"probe against another host", pod("        livenessProbe: {httpGet: {host: 169.254.169.254, port: 80}}\n"), "privileged_not_allowed"},
		{"hook against another host", pod("        lifecycle: {postStart: {tcpSocket: {host: 10.0.0.1, port: 80}}}\n"), "privileged_not_allowed"},
		{"service that takes over an address", "apiVersion: v1\nkind: Service\nmetadata: {name: x}\nspec: {externalIPs: [1.1.1.1]}\n", "privileged_not_allowed"},
		{"ingress with raw proxy settings", "apiVersion: networking.k8s.io/v1\nkind: Ingress\nmetadata: {name: x, annotations: {nginx.ingress.kubernetes.io/server-snippet: 'x'}}\nspec: {}\n", "privileged_not_allowed"},
		{"plain image is fine", mk("ghcr.io/acme/x:1", "{capabilities: {drop: [ALL], add: [NET_BIND_SERVICE]}}"), ""},
	} {
		objs, err := k8s.Parse(c.manifest)
		if err != nil {
			t.Fatal(c.name, err)
		}
		r := Evaluate(Rules{AllowedRegistries: []string{"ghcr.io/acme"}, AllowedSafetyProfiles: []string{"as_is"}}, Input{K8sNamespace: "a", Profile: "as_is", Objects: objs})
		got := ""
		if len(r.Violations) > 0 {
			got = r.Violations[0].Rule
		}
		if got != c.rule {
			t.Errorf("%s: got %q, want %q", c.name, got, c.rule)
		}
	}
	if Validate(Rules{AllowedRegistries: []string{"ghcr.io/acme"}}, Rules{AllowedRegistries: []string{"ghcr.io/acme-evil"}}) == "" {
		t.Error("a namespace may widen the global registry list with a look-alike")
	}
}
