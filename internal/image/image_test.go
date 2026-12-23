package image

import (
	"strings"
	"testing"
)

// TestParse covers the shapes that used to have a parser each: ports, tags, digests and plain names.
func TestParse(t *testing.T) {
	dig := "sha256:" + strings.Repeat("ab", 32)
	for in, want := range map[string]Ref{
		"nginx":                              {Name: "nginx"},
		"nginx:1.27":                         {Name: "nginx", Tag: "1.27"},
		"localhost:5000/shop/web":            {Name: "localhost:5000/shop/web"},
		"localhost:5000/shop/web:2":          {Name: "localhost:5000/shop/web", Tag: "2"},
		"ghcr.io/acme/web:2@" + dig:          {Name: "ghcr.io/acme/web", Tag: "2", Digest: dig},
		"localhost:5000/shop/web@" + dig:     {Name: "localhost:5000/shop/web", Digest: dig},
		" ghcr.io/acme/web:LATEST ":          {Name: "ghcr.io/acme/web", Tag: "LATEST"},
		"docker.io/library/postgres:16@junk": {Name: "docker.io/library/postgres", Tag: "16", Digest: "junk"},
	} {
		got := Parse(in)
		if got != want {
			t.Errorf("Parse(%q) = %+v, want %+v", in, got, want)
		}
		if got.String() != strings.TrimSpace(in) {
			t.Errorf("%q does not survive a round trip: %q", in, got.String())
		}
	}
	if r := Parse("a/b:1@" + dig); !r.Pinned() || r.Tagged() != "a/b:1" || r.Short() != "b" {
		t.Errorf("pinned reference: %+v", r)
	}
	if Parse("a/b:1@sha256:short").Pinned() || Parse("a/b:1").Pinned() || !Parse("x:Latest").Latest() {
		t.Error("a short digest or a tag is not a pin, and latest is found in any case")
	}
}
