package scan

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/KazzyAPI/control-8/internal/image"
	"github.com/KazzyAPI/control-8/internal/redact"
)

const (
	maxQuestion = 4 << 10
	// trivyTime ends a scan that hangs.
	trivyTime = 10 * time.Minute
	// trivySchema is the version of Trivy's report that this package reads. In another one the findings could have moved, and an image
	// would look clean.
	trivySchema = 2
)

// Trivy runs the program with some arguments and returns what it prints.
type Trivy func(ctx context.Context, args ...string) ([]byte, error)

// Program is the Trivy at a path. Of an image for several platforms it looks at the one that runs here, unless TRIVY_PLATFORM says
// otherwise.
func Program(path string) Trivy {
	return func(ctx context.Context, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, path, args...)
		cmd.Env = append([]string{"TRIVY_PLATFORM=" + runtime.GOOS + "/" + runtime.GOARCH}, os.Environ()...)
		out, err := cmd.Output()
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			err = fmt.Errorf("%w: %s", err, exit.Stderr)
		}
		return out, err
	}
}

// Adapter is the scanner's side of the contract, answered with Trivy, for clusters that have no scanner yet (D-181).
type Adapter struct {
	token string
	trivy Trivy
	turn  chan struct{}
}

// NewAdapter answers whoever knows the token. It scans one image at a time, because Trivy locks its cache.
func NewAdapter(token string, trivy Trivy) *Adapter {
	return &Adapter{token: token, trivy: trivy, turn: make(chan struct{}, 1)}
}

// answer is what Client reads as a report.
type answer struct {
	Image  string `json:"image"`
	Counts Counts `json:"vulnerabilities"`
}

// ServeHTTP answers a question about one exact image. A scan that has started goes on when nobody waits for it any more: the layers stay
// in Trivy's cache, so asking again is quick.
func (a *Adapter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	given, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if subtle.ConstantTimeCompare([]byte(given), []byte(a.token)) == 0 {
		http.Error(w, "wrong token", http.StatusUnauthorized)
		return
	}
	var q question
	if json.NewDecoder(io.LimitReader(r.Body, maxQuestion)).Decode(&q) != nil || !image.Parse(q.Image).Pinned() {
		http.Error(w, "send an image with its digest", http.StatusBadRequest)
		return
	}
	select {
	case a.turn <- struct{}{}:
		defer func() { <-a.turn }()
	case <-r.Context().Done():
		return
	}
	counts, err := a.scan(context.WithoutCancel(r.Context()), q.Image)
	if err != nil {
		slog.Warn("scan failed", "image", q.Image, "err", redact.Text(err.Error()))
		http.Error(w, "the scan failed; the log says why", http.StatusBadGateway)
		return
	}
	slog.Info("scanned", "image", q.Image, "found", counts.String())
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(answer{Image: q.Image, Counts: counts})
}

// Refresh renews Trivy's list of vulnerabilities if it is out of date, so that no question has to wait for that.
func (a *Adapter) Refresh(ctx context.Context) {
	a.turn <- struct{}{}
	defer func() { <-a.turn }()
	if _, err := a.run(ctx, "image", "--quiet", "--download-db-only"); err != nil {
		slog.Warn("the list of vulnerabilities was not renewed", "err", redact.Text(err.Error()))
	}
}

func (a *Adapter) run(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, trivyTime)
	defer cancel()
	return a.trivy(ctx, args...)
}

// scan counts every finding of a complete report about this image. A distribution without security support is a finding too, of unknown
// severity: nobody records its new vulnerabilities, so it can look clean.
func (a *Adapter) scan(ctx context.Context, ref string) (Counts, error) {
	out, err := a.run(ctx, "image", "--quiet", "--format", "json", "--scanners", "vuln", "--image-src", "remote", "--", ref)
	if err != nil {
		return Counts{}, err
	}
	var found struct {
		SchemaVersion int
		ArtifactName  string
		Metadata      struct{ OS struct{ EOSL bool } }
		Results       []struct {
			Vulnerabilities []struct{ Severity string }
		}
	}
	if err := json.Unmarshal(out, &found); err != nil {
		return Counts{}, fmt.Errorf("read the report: %w", err)
	}
	if found.SchemaVersion != trivySchema || found.ArtifactName != ref {
		return Counts{}, fmt.Errorf("not a report about this image that can be read: version %d about %q", found.SchemaVersion, found.ArtifactName)
	}
	var c Counts
	by := map[string]*int{"CRITICAL": &c.Critical, "HIGH": &c.High, "MEDIUM": &c.Medium, "LOW": &c.Low}
	for _, part := range found.Results {
		for _, v := range part.Vulnerabilities {
			n := by[v.Severity]
			if n == nil {
				n = &c.Unknown
			}
			*n++
		}
	}
	if found.Metadata.OS.EOSL {
		slog.Warn("the distribution of this image gets no security fixes any more", "image", ref)
		c.Unknown++
	}
	return c, nil
}
