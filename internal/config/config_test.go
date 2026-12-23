package config

import (
	"errors"
	"slices"
	"testing"
	"time"
)

// ARC config table: defaults, validation, _FILE variants; exit-2 errors name the variable.
// Presets are PRD-041.
func TestConfigTable(t *testing.T) {
	files := map[string]string{"/s/tok": "[]\n", "/s/bg": "x"}
	cases := []struct {
		name string
		env  map[string]string
		// wantVar is the variable that the error names, or "" for a valid configuration.
		wantVar string
	}{
		{"minimal", map[string]string{"C8_PUBLIC_URL": "https://x"}, ""},
		{"missing public url", map[string]string{}, "C8_PUBLIC_URL"},
		{"bad public url", map[string]string{"C8_PUBLIC_URL": "nope"}, "C8_PUBLIC_URL"},
		{"bad duration", map[string]string{"C8_PUBLIC_URL": "https://x", "C8_GRANT_MAX": "4x"}, "C8_GRANT_MAX"},
		{"grant max over cap", map[string]string{"C8_PUBLIC_URL": "https://x", "C8_GRANT_MAX": "48h"}, "C8_GRANT_MAX"},
		{"digest poll 0 ok", map[string]string{"C8_PUBLIC_URL": "https://x", "C8_DIGEST_POLL": "0"}, ""},
		{"events replay 0 bad", map[string]string{"C8_PUBLIC_URL": "https://x", "C8_EVENTS_REPLAY": "0"}, "C8_EVENTS_REPLAY"},
		{"targets not json", map[string]string{"C8_PUBLIC_URL": "https://x", "C8_TARGETS": "{"}, "C8_TARGETS"},
		{"tokens from file", map[string]string{"C8_PUBLIC_URL": "https://x", "C8_TOKENS_FILE": "/s/tok"}, ""},
		{"both env and file", map[string]string{"C8_PUBLIC_URL": "https://x", "C8_TOKENS": "[]", "C8_TOKENS_FILE": "/s/tok"}, "C8_TOKENS"},
		{"missing file", map[string]string{"C8_PUBLIC_URL": "https://x", "C8_BREAKGLASS_HASH_FILE": "/nope"}, "C8_BREAKGLASS_HASH_FILE"},
		{"oidc half set", map[string]string{"C8_PUBLIC_URL": "https://x", "C8_OIDC_ISSUER": "https://i"}, "C8_OIDC_CLIENT_ID"},
		{"presets ok", map[string]string{"C8_PUBLIC_URL": "https://x", "C8_ENVIRONMENT_PRESETS": `[{"name":"qa","tier":"non-prod"}]`}, ""},
		{"presets bad tier", map[string]string{"C8_PUBLIC_URL": "https://x", "C8_ENVIRONMENT_PRESETS": `[{"name":"qa","tier":"x"}]`}, "C8_ENVIRONMENT_PRESETS"},
		{"public url over http", map[string]string{"C8_PUBLIC_URL": "http://c8.example.com"}, "C8_PUBLIC_URL"},
		{"public url on this machine", map[string]string{"C8_PUBLIC_URL": "http://localhost:8000"}, ""},
		{"issuer over http", map[string]string{"C8_PUBLIC_URL": "https://x", "C8_OIDC_ISSUER": "http://sso.example.com", "C8_OIDC_CLIENT_ID": "c8"}, "C8_OIDC_ISSUER"},
		{"Google for everybody", map[string]string{"C8_PUBLIC_URL": "https://x", "C8_OIDC_ISSUER": "https://accounts.google.com", "C8_OIDC_CLIENT_ID": "c8"}, "C8_OIDC_ORGANIZATION"},
		{"Google for one company", map[string]string{"C8_PUBLIC_URL": "https://x", "C8_OIDC_ISSUER": "https://accounts.google.com", "C8_OIDC_CLIENT_ID": "c8", "C8_OIDC_ORGANIZATION": "acme.com"}, ""},
		{"gitlab.com for everybody", map[string]string{"C8_PUBLIC_URL": "https://x", "C8_OIDC_ISSUER": "https://gitlab.com/", "C8_OIDC_CLIENT_ID": "c8", "C8_OIDC_ORGANIZATION": " , "}, "C8_OIDC_ORGANIZATION"},
		{"GitHub for everybody", map[string]string{"C8_PUBLIC_URL": "https://x", "C8_OIDC_ISSUER": "https://github.com/login/oauth", "C8_OIDC_CLIENT_ID": "c8"}, "C8_OIDC_ORGANIZATION"},
		{"GitHub, the wrong address", map[string]string{"C8_PUBLIC_URL": "https://x", "C8_OIDC_ISSUER": "https://github.com", "C8_OIDC_CLIENT_ID": "c8", "C8_OIDC_ORGANIZATION": "acme"}, "C8_OIDC_ISSUER"},
		{"GitLab of the company", map[string]string{"C8_PUBLIC_URL": "https://x", "C8_OIDC_ISSUER": "https://git.acme.com", "C8_OIDC_CLIENT_ID": "c8"}, ""},
		{"webhook over http", map[string]string{"C8_PUBLIC_URL": "https://x", "C8_WEBHOOK_URL": "http://hooks.example.com", "C8_WEBHOOK_SECRET": "s"}, "C8_WEBHOOK_URL"},
		{"webhook without a secret", map[string]string{"C8_PUBLIC_URL": "https://x", "C8_WEBHOOK_URL": "https://hooks.example.com"}, "C8_WEBHOOK_SECRET"},
		{"bad log level", map[string]string{"C8_PUBLIC_URL": "https://x", "C8_LOG_LEVEL": "loud"}, "C8_LOG_LEVEL"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, err := Load(func(k string) string { return tc.env[k] }, func(p string) ([]byte, error) {
				if s, ok := files[p]; ok {
					return []byte(s), nil
				}
				return nil, errors.New("nf")
			})
			if tc.wantVar == "" {
				if err != nil {
					t.Fatal(err)
				}
				if c.Listen != ":8000" || c.GrantMax != 4*time.Hour || c.DataDir != "/var/lib/control8" {
					t.Fatalf("bad defaults: %+v", c)
				}
				return
			}
			var ce *Error
			if !errors.As(err, &ce) || ce.Var != tc.wantVar {
				t.Fatalf("want error on %s, got %v", tc.wantVar, err)
			}
		})
	}
}

// AUTH-001, AUTH-008: what the login page says, and the lists, which may have commas or spaces in between.
func TestSignIn(t *testing.T) {
	set := map[string]string{"C8_PUBLIC_URL": "https://x", "C8_OIDC_ORGANIZATION": "acme.com, acme.org", "C8_OIDC_SCOPES": "openid  profile"}
	c, err := Load(func(k string) string { return set[k] }, func(string) ([]byte, error) { return nil, errors.New("nf") })
	if err != nil || c.OIDCName != "your company account" || !slices.Equal(c.OIDCOrganizations, []string{"acme.com", "acme.org"}) || !slices.Equal(c.OIDCScopes, []string{"openid", "profile"}) {
		t.Fatalf("%+v %v", c, err)
	}
}

// POL-R13: in a cluster the pod knows its own namespace, which no app may be deployed to.
func TestHome(t *testing.T) {
	for file, want := range map[string]string{homeFile: "control8", "/elsewhere": ""} {
		c, err := Load(func(k string) string { return map[string]string{"C8_PUBLIC_URL": "https://x"}[k] }, func(p string) ([]byte, error) {
			if p != file {
				return nil, errors.New("nf")
			}
			return []byte("control8\n"), nil
		})
		if err != nil || c.Home != want {
			t.Fatalf("%s: %q %v", file, c.Home, err)
		}
	}
}
