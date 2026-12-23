package scan

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// REL-004, REL-005: only a complete report about the exact image counts; everything else is an error.
func TestScanFailsClosed(t *testing.T) {
	const img = "ghcr.io/acme/web:1@sha256:aa"
	for name, c := range map[string]struct {
		code int
		body string
		ok   bool
	}{
		"clean":          {200, `{"image":"` + img + `","vulnerabilities":{"critical":0,"high":0,"medium":0,"low":0}}`, true},
		"still scanning": {202, `{"image":"` + img + `","vulnerabilities":{"critical":0,"high":0,"medium":0,"low":0}}`, false},
		"other image":    {200, `{"image":"ghcr.io/acme/web:1","vulnerabilities":{"critical":0,"high":0,"medium":0,"low":0}}`, false},
		"no report":      {200, `{"image":"` + img + `"}`, false},
		"missing high":   {200, `{"image":"` + img + `","vulnerabilities":{"critical":0,"medium":0,"low":0}}`, false},
		"negative":       {200, `{"image":"` + img + `","vulnerabilities":{"critical":-1,"high":0,"medium":0,"low":0}}`, false},
		"not json":       {200, `<html>login</html>`, false},
		"redirect":       {302, ``, false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			if string(b) != `{"image":"`+img+`"}` || r.Header.Get("Authorization") != "Bearer tok" {
				t.Errorf("%s: request %s %s", name, b, r.Header.Get("Authorization"))
			}
			w.Header().Set("Location", "/elsewhere")
			w.WriteHeader(c.code)
			io.WriteString(w, c.body)
		}))
		if _, err := New(srv.URL, "tok").Scan(context.Background(), img); (err == nil) != c.ok {
			t.Errorf("%s: err = %v", name, err)
		}
		srv.Close()
	}
	if _, err := New("http://127.0.0.1:1", "").Scan(context.Background(), img); err == nil {
		t.Error("unreachable scanner passed")
	}
}

// REL-006
func TestThresholds(t *testing.T) {
	c := Counts{Critical: 1, High: 2, Medium: 4, Low: 8, Unknown: 16}
	for from, want := range map[string]int{"any": 31, "": 31, "typo": 31, "low": 15, "medium": 7, "high": 3, "critical": 1} {
		if got := c.Blocking(from); got != want {
			t.Errorf("%q = %d want %d", from, got, want)
		}
	}
	if Stricter("critical", "") != "any" || Stricter("critical", "high") != "high" || Stricter("medium", "medium") != "medium" {
		t.Error("Stricter")
	}
	if (Counts{High: 1}).Within(Counts{Critical: 5}) || !(Counts{High: 1}).Within(Counts{High: 1}) {
		t.Error("Within")
	}
}
