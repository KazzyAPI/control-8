// Package scan asks the configured vulnerability scanner about one exact image (D-159). Anything that is not a complete,
// well-formed answer for that image is an error, and the caller blocks the release on it.
package scan

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"

	"github.com/KazzyAPI/control-8/internal/outbound"
)

const maxReport = 1 << 20

// Counts are the known vulnerabilities of one image by severity.
type Counts struct {
	Critical int `json:"critical"`
	High     int `json:"high"`
	Medium   int `json:"medium"`
	Low      int `json:"low"`
	Unknown  int `json:"unknown"`
}

// Severities are the policy thresholds: "any" blocks on every known vulnerability, the others on that severity and above.
var Severities = []string{"any", "low", "medium", "high", "critical"}

// Stricter returns the threshold that blocks more; an empty one counts as "any".
func Stricter(a, b string) string {
	return Severities[min(max(slices.Index(Severities, a), 0), max(slices.Index(Severities, b), 0))]
}

// Blocking counts the vulnerabilities at or above the threshold. An unrecognised threshold is treated as "any".
func (c Counts) Blocking(from string) int {
	by := []int{c.Unknown, c.Low, c.Medium, c.High, c.Critical}
	n := 0
	for _, v := range by[max(slices.Index(Severities, from), 0):] {
		n += v
	}
	return n
}

// Within reports that c has no more findings than o at any severity.
func (c Counts) Within(o Counts) bool {
	return c.Critical <= o.Critical && c.High <= o.High && c.Medium <= o.Medium && c.Low <= o.Low && c.Unknown <= o.Unknown
}

func (c Counts) String() string {
	return fmt.Sprintf("%d critical, %d high, %d medium, %d low, %d unknown", c.Critical, c.High, c.Medium, c.Low, c.Unknown)
}

// Client asks one scanner.
type Client struct {
	URL, Token string
	HTTP       *http.Client
}

// New returns a client for the scanner at url. It follows no redirects, because one could move the question or the token to another
// host; a redirect counts as a failed scan.
func New(url, token string) *Client {
	return &Client{URL: url, Token: token, HTTP: outbound.Client(0)}
}

type question struct {
	Image string `json:"image"`
}

// report is the scanner's answer. Every count is a pointer, so that a missing one can be told from a zero; only unknown may be missing.
type report struct {
	Image string `json:"image"`
	Vulns *struct {
		Critical *int `json:"critical"`
		High     *int `json:"high"`
		Medium   *int `json:"medium"`
		Low      *int `json:"low"`
		Unknown  *int `json:"unknown"`
	} `json:"vulnerabilities"`
}

// Scan returns what is known about one image, named as repo:tag@sha256:…. An error completes the sentence "the scanner gave no report", and
// is a *url.Error when there was no answer at all.
func (c *Client) Scan(ctx context.Context, image string) (Counts, error) {
	body, err := json.Marshal(question{Image: image})
	if err != nil {
		return Counts{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
	if err != nil {
		return Counts{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Counts{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Counts{}, fmt.Errorf("it answered HTTP %d", resp.StatusCode)
	}
	var out report
	if json.NewDecoder(io.LimitReader(resp.Body, maxReport)).Decode(&out) != nil || out.Vulns == nil {
		return Counts{}, errors.New("its answer is not a report")
	}
	if out.Image != image {
		return Counts{}, errors.New("it answered for a different image")
	}
	v := out.Vulns
	if v.Unknown == nil {
		v.Unknown = new(int)
	}
	for _, n := range []*int{v.Critical, v.High, v.Medium, v.Low, v.Unknown} {
		if n == nil || *n < 0 {
			return Counts{}, errors.New("its report is incomplete")
		}
	}
	return Counts{Critical: *v.Critical, High: *v.High, Medium: *v.Medium, Low: *v.Low, Unknown: *v.Unknown}, nil
}
