package gitops

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const sha = "0123456789abcdef0123456789abcdef01234567"

func archive(commit string, files map[string]string) []byte {
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	if commit != "" {
		tw.WriteHeader(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": commit}})
	}
	for n, s := range files {
		tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "repo-0123456/" + n, Mode: 0o644, Size: int64(len(s))})
		tw.Write([]byte(s))
	}
	tw.WriteHeader(&tar.Header{Typeflag: tar.TypeSymlink, Name: "repo-0123456/apps/shop/api/link.yaml", Linkname: "/etc/passwd"})
	tw.Close()
	gz.Close()
	return b.Bytes()
}

// GIT-001, GIT-002
func TestFetch(t *testing.T) {
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer ro" {
			w.WriteHeader(404)
			return
		}
		w.Write(body)
	}))
	defer srv.Close()
	src := Source{URL: srv.URL, Token: "ro"}
	body = archive(sha, map[string]string{"apps/shop/api/app.yaml": "name: API\n", "README.md": "x", "other/a.yaml": "x"})
	commit, files, err := src.Fetch(context.Background())
	if err != nil || commit != sha || len(files) != 1 || files["apps/shop/api/app.yaml"] != "name: API\n" {
		t.Fatal(commit, files, err)
	}
	for name, b := range map[string][]byte{"no commit": archive("", nil), "html": []byte("<html>"), "big file": archive(sha, map[string]string{"apps/a/b/x.yaml": strings.Repeat("a", maxFile+1)}),
		"bomb": archive(sha, map[string]string{"big.bin": strings.Repeat("a", maxTotal+1)}), "cut short": archive(sha, map[string]string{"apps/a/b/x.yaml": "a"})[:60]} {
		if body = b; true {
			if _, _, err := src.Fetch(context.Background()); err == nil {
				t.Errorf("%s accepted", name)
			}
		}
	}
	if _, _, err := (Source{URL: srv.URL}).Fetch(context.Background()); err == nil {
		t.Error("a 404 was accepted")
	}
}

// GIT-003, GIT-004: a broken app is reported on its own, files stay inside the app's folder, and a merge cannot hand out admin.
func TestParse(t *testing.T) {
	env := "environments: {dev: {manifests: [d.yaml, s.yaml]}}\n"
	files := map[string]string{
		"apps/shop/api/app.yaml": "name: API\nimage: ghcr.io/acme/api\nbindings: [{group: devs, role: operator}]\n" + env,
		"apps/shop/api/d.yaml":   "a: 1", "apps/shop/api/s.yaml": "b: 2\n",
		"apps/shop/typo/app.yaml":     "name: X\nimagee: y\n",
		"apps/shop/admin/app.yaml":    "name: X\nbindings: [{group: devs, role: admin}]\n",
		"apps/shop/escape/app.yaml":   "name: X\nenvironments: {dev: {manifests: [../api/d.yaml]}}\n",
		"apps/shop/missing/app.yaml":  "name: X\nenvironments: {dev: {manifests: [no.yaml]}}\n",
		"apps/shop/Bad_Name/app.yaml": "name: X\n",
		"apps/shop/level/app.yaml":    "name: X\naccessLevel: Prod\n",
		"apps/shop/pr/app.yaml":       "name: X\npipelines: [{repository: a/b, ref: refs/pull/1/merge, environments: [dev]}]\n",
		"apps/shop/anyref/app.yaml":   "name: X\npipelines: [{repository: a/b, ref: '*', environments: [dev]}]\n",
		"apps/shop/anyrepo/app.yaml":  "name: X\npipelines: [{repository: 'a/*', environments: [dev]}]\n",
		"apps/shop/noenv/app.yaml":    "name: X\npipelines: [{repository: a/b, environments: [dev]}]\n",
	}
	ok := 0
	for _, a := range Parse(files) {
		if a.Slug != "api" {
			if a.Err == nil {
				t.Errorf("%s accepted", a.Path)
			}
			continue
		}
		ok++
		if e := a.Environments["dev"]; a.Err != nil || e.Manifests != "a: 1\n---\nb: 2\n" || e.Profile != "managed_rollout" || a.AccessLevel != "non-prod" || a.Product != "shop" {
			t.Errorf("%+v", a)
		}
	}
	if ok != 1 {
		t.Error("good app missing")
	}
}
