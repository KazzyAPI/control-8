package api

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KazzyAPI/control-8/internal/config"
	"github.com/KazzyAPI/control-8/internal/store"
)

// API-007: the health checks answer without a session, and every answer carries a request id.
func TestHealthReadyRequestID(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	h := New(t.Context(), db, slog.New(slog.NewJSONHandler(&buf, nil)), &config.Config{PublicURL: "http://localhost:8000", EventsReplay: 10}, nil, nil)
	for _, p := range []string{"/healthz", "/readyz", "/api/v1/nope"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", p, nil))
		if !strings.HasPrefix(rec.Header().Get("X-Request-Id"), "req_") {
			t.Fatalf("%s: missing request id", p)
		}
		if p != "/api/v1/nope" && rec.Code != 200 || p == "/api/v1/nope" && rec.Code != 404 {
			t.Fatalf("%s: status %d", p, rec.Code)
		}
	}
	if !strings.Contains(buf.String(), `"request_id"`) {
		t.Fatal("access log lacks request_id")
	}
	db.Close()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("readyz with closed db = %d", rec.Code)
	}
}
