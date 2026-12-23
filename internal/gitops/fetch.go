// Package gitops reads the application repository (D-160): one folder per app, apps/<product>/<app>/app.yaml plus plain
// manifests. It downloads the archive of one branch with a read-only token and never writes to Git or to disk.
package gitops

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"strings"
)

// The most that is read of one YAML file, and of the whole archive once unpacked.
const (
	maxFile  = 1 << 20
	maxTotal = 64 << 20
)

// Source is where the archive of the application repository is.
type Source struct {
	URL, Token string
	// HTTP is the client to use; nil means http.DefaultClient.
	HTTP *http.Client
}

// Files are the YAML files under apps/, by path.
type Files map[string]string

var commitRe = regexp.MustCompile(`^[0-9a-f]{40,64}$`)

// Fetch downloads the .tar.gz archive and returns its commit and its files. A Git host may redirect to its download server; net/http
// drops the token when that is another host.
func (s Source) Fetch(ctx context.Context) (commit string, files Files, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
	if err != nil {
		return "", nil, err
	}
	if s.Token != "" {
		req.Header.Set("Authorization", "Bearer "+s.Token)
	}
	c := s.HTTP
	if c == nil {
		c = http.DefaultClient
	}
	resp, err := c.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("the Git host answered HTTP %d", resp.StatusCode)
	}
	gz, err := gzip.NewReader(resp.Body)
	if err != nil {
		return "", nil, errors.New("the Git host did not return a .tar.gz archive")
	}
	return unpack(gz)
}

// unpack reads the tar archive. The commit is in its global header, which git archive writes and GitHub, GitLab, Gitea and Bitbucket
// serve. Every entry is inside one top folder, whose name does not matter.
func unpack(r io.Reader) (commit string, files Files, err error) {
	total := &io.LimitedReader{R: r, N: maxTotal}
	tr := tar.NewReader(total)
	files = Files{}
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) && total.N > 0 {
			break
		}
		if err != nil {
			return "", nil, errors.New("the archive is damaged or larger than 64 MiB")
		}
		if h.Typeflag == tar.TypeXGlobalHeader {
			commit = h.PAXRecords["comment"]
			continue
		}
		_, name, _ := strings.Cut(path.Clean(h.Name), "/")
		if h.Typeflag != tar.TypeReg || !strings.HasPrefix(name, "apps/") || path.Ext(name) != ".yaml" && path.Ext(name) != ".yml" {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(tr, maxFile+1))
		if err != nil || len(b) > maxFile {
			return "", nil, fmt.Errorf("%s is damaged or larger than 1 MiB", name)
		}
		files[name] = string(b)
	}
	if !commitRe.MatchString(commit) {
		return "", nil, errors.New("the archive does not name its commit")
	}
	return commit, files, nil
}
