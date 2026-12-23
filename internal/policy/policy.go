// Package policy evaluates revisions against the merged rules (05, Policy). It reads nothing but its input.
package policy

import (
	"fmt"
	"path"
	"slices"
	"strings"

	rt "github.com/KazzyAPI/control-8/internal/runtime"
	k8s "github.com/KazzyAPI/control-8/internal/runtime/kubernetes"
	"github.com/KazzyAPI/control-8/internal/scan"
)

// Rules is one policy document, global or of a namespace.
type Rules struct {
	AllowedRegistries     []string `json:"allowed_registries"`
	AllowedK8sNamespaces  []string `json:"allowed_k8s_namespaces"`
	RequiredLabels        []string `json:"required_labels"`
	ProtectedDBApproval   bool     `json:"protected_db_approval"`
	AllowedSafetyProfiles []string `json:"allowed_safety_profiles"`
	AllowedBindPrefixes   []string `json:"allowed_bind_prefixes"`
	AllowPrivileged       bool     `json:"allow_privileged"`
	// AllowedProducts may place apps in the namespace; empty means any (POL-R15).
	AllowedProducts []string `json:"allowed_products"`
	// BlockSeverity is the scan severity from which a finding blocks a prod release; "any" by default (POL-R17).
	BlockSeverity string `json:"block_severity"`
}

// Violation is one broken rule; Service is the Kind/name it is about.
type Violation struct {
	Rule    string `json:"rule"`
	Service string `json:"service,omitempty"`
	Message string `json:"message"`
}

// Result is the verdict on one revision.
type Result struct {
	Allowed          bool        `json:"allowed"`
	RequiresApproval bool        `json:"requires_approval"`
	Violations       []Violation `json:"violations"`
	ApprovalReasons  []string    `json:"approval_reasons"`
}

// Rules returns the names of the broken rules, each once, in order.
func (r Result) Rules() []string {
	var out []string
	for _, v := range r.Violations {
		if !slices.Contains(out, v.Rule) {
			out = append(out, v.Rule)
		}
	}
	return out
}

// Input is a parsed revision before rendering. DBChanged covers the first apply, a database workload whose spec is not the deployed
// one, and a changed profile (POL-R9); the caller works it out.
type Input struct {
	K8sNamespace string
	// Home is the namespace of Control 8 itself. An app in it could use its credentials for the cluster.
	Home             string
	Profile          string
	Objects          []rt.Object
	DatabaseServices []string
	DBChanged        bool
}

// nothing is an entry that matches no name: an empty list would mean any.
const nothing = "-"

// Norm fills in what an older or shorter document leaves out, so lists are written as [].
func (r Rules) Norm() Rules {
	for _, l := range []*[]string{&r.AllowedRegistries, &r.AllowedK8sNamespaces, &r.RequiredLabels, &r.AllowedSafetyProfiles, &r.AllowedBindPrefixes, &r.AllowedProducts} {
		if *l == nil {
			*l = []string{}
		}
	}
	if r.BlockSeverity == "" {
		r.BlockSeverity = "any"
	}
	return r
}

func glob(pattern, s string) bool {
	if p, ok := strings.CutSuffix(pattern, "*"); ok {
		return strings.HasPrefix(s, p)
	}
	return pattern == s
}

func under(p, prefix string) bool {
	p, prefix = path.Clean(p), path.Clean(prefix)
	return p == prefix || prefix == "/" || strings.HasPrefix(p, prefix+"/")
}

// inRegistry matches an image, or a narrower prefix, against an allowed prefix on a path boundary: ghcr.io/acme covers ghcr.io/acme/web
// and neither ghcr.io/acme-evil nor ghcr.io.evil.test. After a bare host a colon starts a port, so it only ends a prefix with a path.
func inRegistry(img, prefix string) bool {
	prefix = strings.TrimSuffix(prefix, "/")
	rest, ok := strings.CutPrefix(img, prefix)
	if !ok || prefix == "" {
		return false
	}
	return rest == "" || rest[0] == '/' || strings.Contains(prefix, "/") && (rest[0] == ':' || rest[0] == '@')
}

// canonical writes out the registry that a short image name leaves to the runtime.
func canonical(img string) string {
	first, _, ok := strings.Cut(img, "/")
	switch {
	case !ok:
		return "docker.io/library/" + img
	case strings.ContainsAny(first, ".:") || first == "localhost":
		return img
	}
	return "docker.io/" + img
}

func anyOf(list []string, match func(entry, s string) bool, s string) bool {
	return slices.ContainsFunc(list, func(e string) bool { return match(e, s) })
}

// narrowed is the entries of ns that global allows too. An empty global list allows everything, and an empty result allows nothing.
func narrowed(global, ns []string, match func(entry, s string) bool) []string {
	var out []string
	for _, n := range ns {
		if len(global) == 0 || anyOf(global, match, n) {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		return []string{nothing}
	}
	return out
}

func equal(a, b string) bool { return a == b }

// Merge combines the global rules with those of a namespace, which may be nil (05 table). A list that the namespace leaves empty is
// inherited. Validate has made sure that its registries and bind prefixes are within the global ones.
func Merge(g Rules, ns *Rules) Rules {
	if ns == nil {
		return g.Norm()
	}
	e := g
	if len(ns.AllowedRegistries) > 0 {
		e.AllowedRegistries = ns.AllowedRegistries
	}
	if len(ns.AllowedBindPrefixes) > 0 {
		e.AllowedBindPrefixes = ns.AllowedBindPrefixes
	}
	if len(ns.AllowedK8sNamespaces) > 0 {
		e.AllowedK8sNamespaces = narrowed(g.AllowedK8sNamespaces, ns.AllowedK8sNamespaces, glob)
	}
	if len(ns.AllowedProducts) > 0 {
		e.AllowedProducts = narrowed(g.AllowedProducts, ns.AllowedProducts, equal)
	}
	if len(ns.AllowedSafetyProfiles) > 0 {
		e.AllowedSafetyProfiles = slices.DeleteFunc(slices.Clone(g.AllowedSafetyProfiles), func(p string) bool { return !slices.Contains(ns.AllowedSafetyProfiles, p) })
	}
	e.RequiredLabels = slices.Concat(g.RequiredLabels, ns.RequiredLabels)
	slices.Sort(e.RequiredLabels)
	e.RequiredLabels = slices.Compact(e.RequiredLabels)
	e.ProtectedDBApproval = g.ProtectedDBApproval || ns.ProtectedDBApproval
	e.AllowPrivileged = g.AllowPrivileged && ns.AllowPrivileged
	if ns.BlockSeverity != "" {
		e.BlockSeverity = scan.Stricter(g.BlockSeverity, ns.BlockSeverity)
	}
	return e.Norm()
}

// ProductAllowed is POL-R15: whether an application of the product may be placed in a namespace with these merged rules.
func (r Rules) ProductAllowed(product string) bool {
	return len(r.AllowedProducts) == 0 || slices.Contains(r.AllowedProducts, product)
}

// Validate says why a namespace document may not be stored: it would widen the global one. "" means it may.
func Validate(g, ns Rules) string {
	for _, r := range ns.AllowedRegistries {
		if len(g.AllowedRegistries) > 0 && !slices.ContainsFunc(g.AllowedRegistries, func(p string) bool { return inRegistry(r, p) }) {
			return "allowed_registries entry " + r + " is outside the global list"
		}
	}
	for _, b := range ns.AllowedBindPrefixes {
		if !slices.ContainsFunc(g.AllowedBindPrefixes, func(p string) bool { return under(b, p) }) {
			return "allowed_bind_prefixes entry " + b + " is outside the global list"
		}
	}
	return ""
}

// reserved are the label and annotation keys that only Control 8 or Argo CD may write (K8S-025).
var reserved = []string{"control-8/", "app.kubernetes.io/managed-by", "argocd.argoproj.io/"}

// check evaluates one object and collects what it breaks.
type check struct {
	rules   Rules
	ns      string
	service string
	out     *[]Violation
}

func (c check) add(rule, message string) {
	*c.out = append(*c.out, Violation{rule, c.service, message})
}

func (c check) privileged(what string) {
	if !c.rules.AllowPrivileged {
		c.add("privileged_not_allowed", what+" requires allow_privileged")
	}
}

// Evaluate checks a revision against the merged rules.
func Evaluate(r Rules, in Input) Result {
	res := Result{Violations: []Violation{}, ApprovalReasons: []string{}}
	c := check{rules: r, ns: in.K8sNamespace, out: &res.Violations}
	if !slices.Contains(r.AllowedSafetyProfiles, in.Profile) {
		c.add("safety_profile_not_allowed", "profile "+in.Profile+" is not allowed")
	}
	if n := in.K8sNamespace; strings.HasPrefix(n, "kube-") || n == "default" || n == in.Home || len(r.AllowedK8sNamespaces) > 0 && !anyOf(r.AllowedK8sNamespaces, glob, n) {
		c.add("namespace_not_allowed", "kubernetes namespace "+n+" is not allowed")
	}
	for _, o := range in.Objects {
		c.service = k8s.Name(o)
		c.object(o)
	}
	if r.ProtectedDBApproval && len(in.DatabaseServices) > 0 && in.DBChanged {
		res.RequiresApproval, res.ApprovalReasons = true, []string{"protected_database"}
	}
	res.Allowed = len(res.Violations) == 0
	return res
}

func (c check) object(o rt.Object) {
	if !k8s.Allowed(o) {
		c.add("kind_not_allowed", "kind "+k8s.Kind(o)+" ("+k8s.Str(o, "apiVersion")+") is not allowed")
		return
	}
	if n := k8s.Str(o, "metadata", "namespace"); n != "" && n != c.ns {
		c.add("namespace_not_allowed", "metadata.namespace must be empty or "+c.ns)
	}
	for _, meta := range []rt.Object{k8s.Map(o, "metadata"), k8s.Map(k8s.PodTemplate(o), "metadata")} {
		for _, field := range []string{"labels", "annotations"} {
			for k := range k8s.Map(meta, field) {
				if slices.ContainsFunc(reserved, func(p string) bool { return strings.HasPrefix(k, p) }) {
					c.add("label_forbidden", field+" key "+k+" is reserved")
				}
			}
		}
	}
	c.network(o)
	if k8s.IsWorkload(k8s.Kind(o)) {
		c.workload(o)
	}
}

// network covers the objects that can redirect traffic or reach into the ingress controller of the whole cluster: a Service that claims
// an address it does not own (CVE-2020-8554), and raw proxy configuration in an Ingress (CVE-2021-25742).
func (c check) network(o rt.Object) {
	switch k8s.Kind(o) {
	case "Service":
		if ips, _ := k8s.Dig(o, "spec", "externalIPs").([]any); len(ips) > 0 {
			c.privileged("externalIPs")
		}
	case "Ingress":
		for k := range k8s.Map(o, "metadata", "annotations") {
			if strings.HasSuffix(k, "-snippet") {
				c.privileged("annotation " + k)
			}
		}
	}
}

func (c check) workload(o rt.Object) {
	labels := k8s.Map(o, "metadata", "labels")
	for _, l := range c.rules.RequiredLabels {
		if _, ok := labels[l]; !ok {
			c.add("label_missing", "label "+l+" is required")
		}
	}
	pod := k8s.PodSpec(o)
	for _, v := range k8s.List(pod, "volumes") {
		p, ok := k8s.Dig(v, "hostPath", "path").(string)
		if ok && (strings.Contains(p, "..") || !path.IsAbs(p) || !slices.ContainsFunc(c.rules.AllowedBindPrefixes, func(b string) bool { return under(p, b) })) {
			c.add("host_path_not_allowed", "hostPath "+p+" is not under an allowed prefix")
		}
	}
	for _, k := range []string{"hostNetwork", "hostPID", "hostIPC"} {
		if pod[k] == true {
			c.privileged(k)
		}
	}
	for k, v := range k8s.Map(k8s.PodTemplate(o), "metadata", "annotations") {
		if strings.HasPrefix(k, "container.apparmor.security.beta.kubernetes.io/") && v == "unconfined" {
			c.privileged("AppArmor unconfined")
		}
	}
	c.isolation(k8s.Map(pod, "securityContext"))
	for _, s := range k8s.List(pod, "securityContext", "sysctls") {
		if n := k8s.Str(s, "name"); !podSysctls[n] {
			c.privileged("sysctl " + n)
		}
	}
	for _, ctr := range k8s.Containers(o) {
		c.container(ctr)
	}
}

func (c check) container(ctr rt.Object) {
	img := k8s.Str(ctr, "image")
	if len(c.rules.AllowedRegistries) > 0 && !slices.ContainsFunc(c.rules.AllowedRegistries, func(p string) bool { return inRegistry(canonical(img), p) }) {
		c.add("registry_not_allowed", "image "+img+" is not in an allowed registry")
	}
	sc := k8s.Map(ctr, "securityContext")
	c.isolation(sc)
	for _, k := range []string{"privileged", "allowPrivilegeEscalation"} {
		if sc[k] == true {
			c.privileged(k + ": true")
		}
	}
	added, _ := k8s.Dig(sc, "capabilities", "add").([]any)
	for _, a := range added {
		if !baselineCaps[strings.TrimPrefix(strings.ToUpper(fmt.Sprint(a)), "CAP_")] {
			c.privileged(fmt.Sprint("capability ", a))
		}
	}
	for _, p := range k8s.List(ctr, "ports") {
		if k8s.Int(p, 0, "hostPort") != 0 {
			c.privileged("hostPort")
		}
	}
	for _, handler := range []rt.Object{k8s.Map(ctr, "livenessProbe"), k8s.Map(ctr, "readinessProbe"), k8s.Map(ctr, "startupProbe"),
		k8s.Map(ctr, "lifecycle", "postStart"), k8s.Map(ctr, "lifecycle", "preStop")} {
		if host := k8s.Str(handler, "httpGet", "host") + k8s.Str(handler, "tcpSocket", "host"); host != "" {
			c.privileged("a probe or hook against " + host)
		}
	}
}

// The next three are what the baseline Pod Security Standard of Kubernetes lets a container have. Container runtimes accept a
// capability in any case and with the CAP_ prefix.
var (
	baselineCaps = map[string]bool{"AUDIT_WRITE": true, "CHOWN": true, "DAC_OVERRIDE": true, "FOWNER": true, "FSETID": true, "KILL": true, "MKNOD": true,
		"NET_BIND_SERVICE": true, "SETFCAP": true, "SETGID": true, "SETPCAP": true, "SETUID": true, "SYS_CHROOT": true}
	containerSELinux = map[string]bool{"": true, "container_t": true, "container_init_t": true, "container_kvm_t": true, "container_engine_t": true}
	podSysctls       = map[string]bool{"kernel.shm_rmid_forced": true, "net.ipv4.ip_local_port_range": true, "net.ipv4.ip_unprivileged_port_start": true,
		"net.ipv4.tcp_syncookies": true, "net.ipv4.ping_group_range": true, "net.ipv4.ip_local_reserved_ports": true, "net.ipv4.tcp_keepalive_time": true,
		"net.ipv4.tcp_fin_timeout": true, "net.ipv4.tcp_keepalive_intvl": true, "net.ipv4.tcp_keepalive_probes": true}
)

// isolation finds the settings of a securityContext, of a pod or a container, that switch off the container sandbox.
func (c check) isolation(sc rt.Object) {
	if m := k8s.Str(sc, "procMount"); m != "" && m != "Default" {
		c.privileged("procMount: " + m)
	}
	for _, f := range []string{"seccompProfile", "appArmorProfile"} {
		if k8s.Str(sc, f, "type") == "Unconfined" {
			c.privileged(f + ": Unconfined")
		}
	}
	if se := k8s.Map(sc, "seLinuxOptions"); k8s.Str(se, "user")+k8s.Str(se, "role") != "" || !containerSELinux[k8s.Str(se, "type")] {
		c.privileged("seLinuxOptions")
	}
	if k8s.Dig(sc, "windowsOptions", "hostProcess") == true {
		c.privileged("hostProcess")
	}
}
