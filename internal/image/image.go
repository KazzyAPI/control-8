// Package image takes container image references apart. A reference is name[:tag][@digest], and a colon before the last slash
// belongs to a registry port, not to a tag.
package image

import (
	"regexp"
	"strings"
)

var digest = regexp.MustCompile(`sha256:[0-9a-f]{64}`)

// Ref is a reference in its parts; Tag and Digest are empty when the text has none.
type Ref struct{ Name, Tag, Digest string }

// Parse splits a reference. It never fails: a text without a tag or digest is a name.
func Parse(ref string) Ref {
	name, dig, _ := strings.Cut(strings.TrimSpace(ref), "@")
	r := Ref{Name: name, Digest: dig}
	if i := strings.LastIndex(name, ":"); i > strings.LastIndex(name, "/") {
		r.Name, r.Tag = name[:i], name[i+1:]
	}
	return r
}

// Tagged is the reference without its digest.
func (r Ref) Tagged() string {
	if r.Tag == "" {
		return r.Name
	}
	return r.Name + ":" + r.Tag
}

// String is the reference as text.
func (r Ref) String() string {
	if r.Digest == "" {
		return r.Tagged()
	}
	return r.Tagged() + "@" + r.Digest
}

// Pinned reports whether the reference names one exact image.
func (r Ref) Pinned() bool { return r.Digest != "" && FindDigest(r.Digest) == r.Digest }

// Latest reports whether the tag is latest, which names no version (D-154).
func (r Ref) Latest() bool { return strings.EqualFold(r.Tag, "latest") }

// Short is the last part of the name, such as postgres for docker.io/library/postgres.
func (r Ref) Short() string { return r.Name[strings.LastIndex(r.Name, "/")+1:] }

// FindDigest returns the first complete sha256 digest in a text such as a container status, or "".
func FindDigest(s string) string { return digest.FindString(s) }
