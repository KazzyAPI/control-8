// Package web serves the embedded SPA with history fallback (UI-005).
package web

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// Handler serves the files of fsys. Every other GET or HEAD path gets index.html, except below /api and /auth, which are never shadowed.
// The names of assets contain a hash, so they are cached for good; index.html is never cached.
func Handler(fsys fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if (r.Method != http.MethodGet && r.Method != http.MethodHead) || p == "/api" || p == "/auth" ||
			strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/auth/") {
			http.NotFound(w, r)
			return
		}
		name := strings.TrimPrefix(path.Clean(p), "/")
		if st, err := fs.Stat(fsys, name); name == "" || err != nil || st.IsDir() {
			name = "index.html"
		}
		if name == "index.html" {
			w.Header().Set("Cache-Control", "no-store")
		} else if strings.HasPrefix(name, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		http.ServeFileFS(w, r, fsys, name)
	})
}
