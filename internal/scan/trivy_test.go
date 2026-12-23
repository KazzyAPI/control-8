package scan

import (
	"context"
	"errors"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

const pinned = "ghcr.io/acme/web:1@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func says(out string, err error) Trivy {
	return func(context.Context, ...string) ([]byte, error) { return []byte(out), err }
}

// REL-004, D-181: both sides of the contract understand each other, every finding counts, and whatever is no complete report about this
// image is an error.
func TestD181_TrivyAnswersTheContract(t *testing.T) {
	const about = `"SchemaVersion":2,"ArtifactName":"` + pinned + `"`
	for name, c := range map[string]struct {
		trivy Trivy
		image string
		token string
		want  Counts
		ok    bool
	}{
		"findings": {says(`{`+about+`,"Results":[{"Vulnerabilities":[{"Severity":"CRITICAL"},{"Severity":"HIGH"},{"Severity":"HIGH"}]},
			{"Class":"lang-pkgs"},{"Vulnerabilities":[{"Severity":"MEDIUM"},{"Severity":"LOW"},{"Severity":"UNKNOWN"},{"Severity":"NEW"}]}]}`, nil),
			pinned, "tok", Counts{Critical: 1, High: 2, Medium: 1, Low: 1, Unknown: 2}, true},
		"clean":         {says(`{`+about+`,"Metadata":{"OS":{"Family":"alpine","Name":"3.24.1"}}}`, nil), pinned, "tok", Counts{}, true},
		"end of life":   {says(`{`+about+`,"Metadata":{"OS":{"Family":"alpine","Name":"3.14.10","EOSL":true}}}`, nil), pinned, "tok", Counts{Unknown: 1}, true},
		"failed":        {says(`{`+about+`}`, errors.New("exit status 1")), pinned, "tok", Counts{}, false},
		"no report":     {says(``, nil), pinned, "tok", Counts{}, false},
		"other format":  {says(`{"SchemaVersion":3,"ArtifactName":"`+pinned+`"}`, nil), pinned, "tok", Counts{}, false},
		"other image":   {says(`{"SchemaVersion":2,"ArtifactName":"nginx"}`, nil), pinned, "tok", Counts{}, false},
		"no digest":     {says(`{"SchemaVersion":2,"ArtifactName":"nginx:1"}`, nil), "nginx:1", "tok", Counts{}, false},
		"wrong token":   {says(`{`+about+`}`, nil), pinned, "other", Counts{}, false},
		"without token": {says(`{`+about+`}`, nil), pinned, "", Counts{}, false},
	} {
		srv := httptest.NewServer(NewAdapter("tok", c.trivy))
		got, err := New(srv.URL, c.token).Scan(context.Background(), c.image)
		if (err == nil) != c.ok || got != c.want {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
		srv.Close()
	}
}

// D-181: a scan outlives the question, one runs at a time, and a name cannot pass for an option of the program.
func TestD181_ScanGoesOn(t *testing.T) {
	started, finish, ended := make(chan []string, 2), make(chan struct{}), make(chan error, 2)
	srv := httptest.NewServer(NewAdapter("tok", func(ctx context.Context, args ...string) ([]byte, error) {
		started <- args
		<-finish
		ended <- ctx.Err()
		return nil, errors.New("not needed")
	}))
	defer srv.Close()
	ask := func(image string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		_, err := New(srv.URL, "tok").Scan(ctx, image)
		return err
	}
	option := "--config=/etc/x" + strings.TrimPrefix(pinned, "ghcr.io/acme/web:1")
	for _, image := range []string{option, pinned} {
		if err := ask(image); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s: %v", image, err)
		}
	}
	if args := <-started; !slices.Equal(args[len(args)-2:], []string{"--", option}) {
		t.Errorf("arguments %q", args)
	}
	if len(started) != 0 {
		t.Error("two scans at a time")
	}
	close(finish)
	if err := <-ended; err != nil {
		t.Errorf("the scan was stopped: %v", err)
	}
}

// D-181: the list of vulnerabilities is renewed between scans, never during one, and a failure to do so stops nothing.
func TestD181_Refresh(t *testing.T) {
	var asked [][]string
	a := NewAdapter("tok", func(_ context.Context, args ...string) ([]byte, error) {
		asked = append(asked, args)
		return nil, errors.New("no internet")
	})
	a.Refresh(context.Background())
	if len(asked) != 1 || !slices.Contains(asked[0], "--download-db-only") || len(a.turn) != 0 {
		t.Errorf("asked %q, still busy %d", asked, len(a.turn))
	}
}

// D-181: what the program says when it fails reaches the log.
func TestD181_ProgramReportsItsError(t *testing.T) {
	if _, err := Program("sh")(context.Background(), "-c", "echo no such image >&2; exit 1"); err == nil || !strings.Contains(err.Error(), "no such image") {
		t.Errorf("err = %v", err)
	}
	if out, err := Program("sh")(context.Background(), "-c", "printf %s $TRIVY_PLATFORM"); err != nil || !strings.Contains(string(out), "/") {
		t.Errorf("platform %q, %v", out, err)
	}
}
