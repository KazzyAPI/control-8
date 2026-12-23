package digest

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/crane"
)

// Keychain serves the registry credentials of C8_REGISTRY_AUTH, a Docker config.json. It never prints them. Only credentials written in
// the file are used; credential helpers (credsStore, credHelpers) are not supported.
type Keychain struct{ auths map[string]authn.AuthConfig }

// dockerHub is one registry with two names.
func dockerHub(host string) string {
	if host == "index.docker.io" {
		return "docker.io"
	}
	return host
}

// ParseAuth reads the contents of the config.json; an empty text means anonymous. The error never contains the input.
func ParseAuth(raw string) (*Keychain, error) {
	k := &Keychain{auths: map[string]authn.AuthConfig{}}
	if strings.TrimSpace(raw) == "" {
		return k, nil
	}
	var c struct {
		Auths map[string]authn.AuthConfig `json:"auths"`
	}
	if json.Unmarshal([]byte(raw), &c) != nil {
		return nil, errors.New("not a valid docker config.json")
	}
	for host, auth := range c.Auths {
		host = strings.TrimPrefix(strings.TrimPrefix(host, "https://"), "http://")
		k.auths[dockerHub(strings.TrimSuffix(strings.TrimSuffix(host, "/"), "/v1"))] = auth
	}
	return k, nil
}

// Resolve implements authn.Keychain; a registry without credentials is asked anonymously.
func (k *Keychain) Resolve(r authn.Resource) (authn.Authenticator, error) {
	auth, ok := k.auths[dockerHub(r.RegistryStr())]
	if !ok {
		return authn.Anonymous, nil
	}
	return authn.FromConfig(auth), nil
}

// Redact removes every configured secret from s, because registry errors can echo the request.
func (k *Keychain) Redact(s string) string {
	for _, c := range k.auths {
		for _, v := range []string{c.Auth, c.Password, c.IdentityToken, c.RegistryToken} {
			if v != "" {
				s = strings.ReplaceAll(s, v, "***")
			}
		}
	}
	return s
}

// Resolver asks registries with these credentials (K8S-051).
func (k *Keychain) Resolver() Resolver {
	return func(ctx context.Context, ref string) (string, error) {
		return crane.Digest(ref, crane.WithContext(ctx), crane.WithAuthFromKeychain(k))
	}
}
