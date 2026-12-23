package sso

import (
	"context"
	"errors"
	"net/http"
	neturl "net/url"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/KazzyAPI/control-8/internal/outbound"
)

// retryAfter is how long a failed lookup counts.
const retryAfter = 5 * time.Second

// Issuer signs identity tokens. It is looked up when it is first needed, so that a slow one does not delay the start (AUTH-001). The
// zero value is ready to use.
type Issuer struct {
	client *http.Client

	mu       sync.Mutex
	provider *oidc.Provider
	err      error
	retry    time.Time
}

// Lookup returns the provider at url. A failure counts for a few seconds, so that waiting requests do not line up behind a provider that
// does not answer. An issuer has to be spelled as it spells itself; only a slash at the end, which is easy to get wrong, is forgiven.
func (i *Issuer) Lookup(url string) (*oidc.Provider, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.provider == nil && !time.Now().Before(i.retry) {
		if i.client == nil {
			i.client = outbound.Client(answerTime)
		}
		ctx := oidc.ClientContext(context.Background(), i.client)
		var silent *neturl.Error
		if i.provider, i.err = oidc.NewProvider(ctx, url); i.err != nil && !errors.As(i.err, &silent) {
			other, slash := strings.CutSuffix(url, "/")
			if !slash {
				other += "/"
			}
			if p, err := oidc.NewProvider(ctx, other); err == nil {
				i.provider, i.err = p, nil
			}
		}
		i.retry = time.Now().Add(retryAfter)
	}
	return i.provider, i.err
}
