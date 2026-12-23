// Package redact decides what may be shown (13 RED-*). It fails closed: a value it cannot judge is hidden.
package redact

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	rt "github.com/KazzyAPI/control-8/internal/runtime"
	k8s "github.com/KazzyAPI/control-8/internal/runtime/kubernetes"
)

// Hidden stands in for a value in a manifest. A revision posted with base_revision gets the original value back (RED-009).
const Hidden = "__C8_HIDDEN__"

// ErrUnresolved means a hidden value could not be put back.
var ErrUnresolved = errors.New("a hidden value has no counterpart in the base revision")

const (
	mask        = "••••"
	maxVisible  = 4096
	minEntropy  = 3.5
	minScrubbed = 4
)

// The names and the shapes that give a credential away. The shapes stop at quotes and backslashes, so replacing one inside JSON text
// keeps the text valid.
var (
	nameRe = regexp.MustCompile(`(?i)(^|[_.\-])(password|passwd|pass|pwd|secret|token|key|apikey|credentials?|creds?|private|cert|pem|dsn|auth|session|cookie|salt|signature|sig)([_.\-]|$)`)
	wholes = []string{"DATABASE_URL", "CONNECTION_STRING"}
	camel  = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	shapes = regexp.MustCompile(`eyJ[\w-]+\.[\w-]+\.[\w-]+|(?:AKIA|ASIA)[0-9A-Z]{16}|gh[pousr]_\w{16,}|github_pat_\w{16,}|xox[abprs]-[\w-]{10,}|glpat-[\w-]{10,}|\bsk-[\w-]{16,}|\bc8_\w{16,}|\b(?:Bearer|Basic) [\w.~+/=-]{16,}`)
	pem    = regexp.MustCompile(`-----BEGIN(?:[^"\\]|\\.)*`)
	user   = regexp.MustCompile(`([a-zA-Z][\w+.-]*://)[^/\s"\\@]+@`)
	assign = regexp.MustCompile(`(?i)([\w.\-]*(?:password|passwd|secret|token|api[_-]?key|credential)[\w.\-]*\\?"?\s*[=:]\s*\\?"?)[^\s"\\,;]+`)
	opaque = regexp.MustCompile(`^[A-Za-z0-9+/_=-]{20,}$`)
)

// SensitiveName reports a field name that promises a secret (RED-004).
func SensitiveName(n string) bool {
	return nameRe.MatchString(n) || nameRe.MatchString(camel.ReplaceAllString(n, "${1}_$2")) || slices.Contains(wholes, strings.ToUpper(n))
}

func shaped(v string) bool { return shapes.MatchString(v) || pem.MatchString(v) || user.MatchString(v) }

// SensitiveValue reports a value that looks like a credential, or that cannot be judged (RED-005, RED-007).
func SensitiveValue(v string) bool {
	if !utf8.ValidString(v) || len(v) > maxVisible || strings.Contains(strings.TrimRight(v, "\n"), "\n") || shaped(v) {
		return true
	}
	if !opaque.MatchString(v) {
		return false
	}
	freq, h := map[rune]float64{}, 0.0
	for _, r := range v {
		freq[r]++
	}
	for _, n := range freq {
		p := n / float64(len(v))
		h -= p * math.Log2(p)
	}
	return h >= minEntropy
}

// Text masks credentials inside free text such as driver output and Kubernetes messages (RED-020).
func Text(s string) string {
	s = pem.ReplaceAllString(s, mask)
	s = user.ReplaceAllString(s, "${1}***@")
	s = shapes.ReplaceAllString(s, mask)
	return assign.ReplaceAllString(s, "${1}"+mask)
}

// JSON masks credential shapes in an encoded payload: the last check before it leaves the process.
func JSON(b []byte) []byte {
	if bytes.Contains(b, []byte("-----BEGIN")) {
		b = pem.ReplaceAll(b, []byte(mask))
	}
	b = user.ReplaceAll(b, []byte("${1}***@"))
	return shapes.ReplaceAll(b, []byte(mask))
}

// visitor is told about every string in an object: its path, its value, and whether it is sensitive. It returns the value to keep.
type visitor func(path, v string, sensitive bool) string

// visit walks the objects in place. Paths use the name of a list entry where it has one, so the order of a list does not matter.
func visit(objs []rt.Object, f visitor) {
	for _, o := range objs {
		f.value(o, k8s.Name(o))
	}
}

func (f visitor) value(v any, path string) any {
	switch t := v.(type) {
	case map[string]any:
		f.object(t, path)
	case []any:
		f.list(t, path)
	case string:
		return f(path, t, shaped(t))
	}
	return v
}

func (f visitor) object(o rt.Object, path string) {
	for k, c := range o {
		at := path + "/" + k
		data, isMap := c.(map[string]any)
		env, isList := c.([]any)
		switch {
		case k8s.Kind(o) == "ConfigMap" && isMap && (k == "data" || k == "binaryData"):
			for name, v := range data {
				s := fmt.Sprint(v)
				if n := f(at+"/"+name, s, k == "binaryData" || SensitiveName(name) || SensitiveValue(s)); n != s {
					data[name] = n
				}
			}
		case k == "env" && isList:
			f.env(env, at)
		default:
			o[k] = f.value(c, at)
		}
	}
}

// env judges a variable by its name as well as its value.
func (f visitor) env(vars []any, path string) {
	for i, e := range vars {
		v, _ := e.(map[string]any)
		if v["value"] == nil {
			vars[i] = f.value(e, path+"/"+strconv.Itoa(i))
			continue
		}
		name, s := fmt.Sprint(v["name"]), fmt.Sprint(v["value"])
		if n := f(path+"/"+name, s, s != "" && (SensitiveName(name) || SensitiveValue(s))); n != s {
			v["value"] = n
		}
	}
}

// list also covers command lines: the item after a bare flag such as --password is its value.
func (f visitor) list(l []any, path string) {
	secretNext := false
	for i, c := range l {
		id := strconv.Itoa(i)
		if n := k8s.Dig(c, "name"); n != nil {
			id = fmt.Sprint(n)
		}
		s, ok := c.(string)
		if !ok {
			l[i], secretNext = f.value(c, path+"/"+id), false
			continue
		}
		name, _, assigned := strings.Cut(strings.TrimLeft(s, "-"), "=")
		l[i] = f(path+"/"+id, s, secretNext || shaped(s) || assigned && SensitiveName(name))
		secretNext = strings.HasPrefix(s, "-") && !assigned && SensitiveName(name)
	}
}

// Objects hides sensitive values in place and returns how many it hid.
func Objects(objs []rt.Object) (hidden int) {
	visit(objs, func(_, v string, s bool) string {
		if s && v != Hidden {
			hidden++
			return Hidden
		}
		return v
	})
	return hidden
}

// Values lists what Objects would hide, so the same text can be removed from messages about these objects.
func Values(objs []rt.Object) (out []string) {
	visit(objs, func(_, v string, s bool) string {
		if s && len(v) >= minScrubbed {
			out = append(out, v)
		}
		return v
	})
	return out
}

// Manifests returns the same objects with Hidden in place of what is sensitive. When no object needs that, the text stays as it is;
// Text still covers its comments, which are not part of any object.
func Manifests(text string) string {
	objs, err := k8s.Parse(text)
	if err != nil {
		return Hidden
	}
	if Objects(objs) == 0 {
		return Text(text)
	}
	out, err := k8s.YAML(objs)
	if err != nil {
		return Hidden
	}
	return out
}

// byPath lists the sensitive values by where they are.
func byPath(objs []rt.Object) map[string]string {
	m := map[string]string{}
	visit(objs, func(p, v string, s bool) string {
		if s {
			m[p] = v
		}
		return v
	})
	return m
}

// Restore puts the values of base back where text still says Hidden (RED-009). A value only returns to the path it came from.
func Restore(text, base string) (string, error) {
	if !strings.Contains(text, Hidden) {
		return text, nil
	}
	objs, err := k8s.Parse(text)
	if err != nil {
		return "", err
	}
	old, err := k8s.Parse(base)
	if err != nil {
		return "", ErrUnresolved
	}
	was := byPath(old)
	visit(objs, func(p, v string, _ bool) string {
		if o, ok := was[p]; ok && v == Hidden {
			return o
		}
		return v
	})
	out, err := k8s.YAML(objs)
	if err != nil {
		return "", err
	}
	if strings.Contains(out, Hidden) {
		return "", ErrUnresolved
	}
	return out, nil
}

// Changed lists the hidden fields that differ between two manifests, never their values (RED-008).
func Changed(before, after string) []string {
	a, err1 := k8s.Parse(before)
	b, err2 := k8s.Parse(after)
	out := []string{}
	if err1 != nil || err2 != nil {
		return out
	}
	am, bm := byPath(a), byPath(b)
	for p, v := range bm {
		if o, ok := am[p]; !ok || o != v {
			out = append(out, p)
		}
	}
	for p := range am {
		if _, ok := bm[p]; !ok {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}

// Scrub removes the given values and any credential shapes from a message.
func Scrub(s string, values []string) string {
	for _, v := range values {
		s = strings.ReplaceAll(s, v, mask)
	}
	return Text(s)
}
