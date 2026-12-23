// Package outbound has the HTTP client for the addresses an operator configured: the scanner, the webhook receiver and the identity
// provider.
package outbound

import (
	"net/http"
	"time"
)

// Client returns a client that reports a redirect as the answer instead of following it, so that neither a payload nor a credential goes
// to an address nobody configured. A timeout of 0 leaves the limit to the context of each request.
func Client(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
