// Package config parses the C8_* environment variables (ARC config table).
package config

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Config is the whole configuration. It is read once at start and never changed or written back.
type Config struct {
	Listen, DataDir, PublicURL string
	LogLevel                   string

	// Company sign-in and the first administrator (05).
	OIDCIssuer, OIDCClientID, OIDCClientSecret string
	OIDCGroupsClaim, BootstrapAdminGrp         string
	// OIDCName is what the button on the login page calls the provider. OIDCOrganizations limits who may sign in with it (AUTH-008), and
	// OIDCScopes replaces the scopes that Control 8 picks (AUTH-001).
	OIDCName                      string
	OIDCScopes, OIDCOrganizations []string
	BreakglassHash                string
	// ProductCreatorGroup may create products besides global_admin (MEM-005).
	ProductCreatorGroup string

	GrantMax, GrantMaxCap     time.Duration
	Targets, Tokens           []json.RawMessage
	WebhookURL, WebhookSecret string
	RegistryAuth              string
	DigestPoll                time.Duration
	RolloutTimeout            time.Duration
	TargetCheck               time.Duration
	InformerResync            time.Duration
	EventsReplay              int
	EventsMaxConns            int
	EventsHeartbeat           time.Duration

	// Docker track, not used yet.
	DockerHost, ParachuteURL, ParachuteToken, ParachuteScope string
	ParachutePoll                                            time.Duration

	// The vulnerability scanner asked before every prod apply (D-159).
	ScannerURL, ScannerToken string
	ScannerTimeout           time.Duration

	// The archive of the application repository, and where people browse it (D-160).
	GitURL, GitToken, GitWebURL string
	GitPoll                     time.Duration

	// PipelineIssuer signs the identity tokens of pipelines; empty turns them off (D-170).
	PipelineIssuer string
	// LogsURL is the link template to an app's logs (LOG-002).
	LogsURL string
	// EnvironmentPresets are offered when somebody sets up a product, never applied on their own (PRD-041).
	EnvironmentPresets []Preset
	// Home is the namespace Control 8 itself runs in, or "" outside a cluster (POL-R13).
	Home string
}

// SecureCookies reports whether browsers reach Control 8 over https. Load accepts http only for local addresses.
func (c *Config) SecureCookies() bool { return strings.HasPrefix(c.PublicURL, "https://") }

// Preset is one default environment of C8_ENVIRONMENT_PRESETS.
type Preset struct {
	Name string `json:"name"`
	Tier string `json:"tier"`
}

const defaultPresets = `[{"name":"dev","tier":"non-prod"},{"name":"uat","tier":"non-prod"},{"name":"staging","tier":"prod"},{"name":"prod","tier":"prod"}]`

// Error names the offending variable. Secret values are never part of it.
type Error struct{ Var, Msg string }

func (e *Error) Error() string { return fmt.Sprintf("config: %s: %s", e.Var, e.Msg) }

// env reads variables and keeps the first problem it meets.
type env struct {
	get  func(string) string
	read func(string) ([]byte, error)
	err  error
}

func (e *env) fail(name, msg string) {
	if e.err == nil {
		e.err = &Error{name, msg}
	}
}

// secret returns the variable, or the contents of the file that <name>_FILE names. Setting both is an error.
func (e *env) secret(name string) string {
	v, file := e.get(name), e.get(name+"_FILE")
	switch {
	case file == "":
		return v
	case v != "":
		e.fail(name, "both "+name+" and "+name+"_FILE are set")
		return ""
	}
	b, err := e.read(file)
	if err != nil {
		e.fail(name+"_FILE", "cannot read file")
		return ""
	}
	return strings.TrimRight(string(b), "\r\n")
}

func (e *env) or(name, fallback string) string {
	if v := e.get(name); v != "" {
		return v
	}
	return fallback
}

// off reads a duration for which zero is allowed and means off.
func (e *env) off(name, fallback string) time.Duration {
	v, err := time.ParseDuration(e.or(name, fallback))
	if err != nil || v < 0 {
		e.fail(name, "invalid duration")
	}
	return v
}

func (e *env) duration(name, fallback string) time.Duration {
	v := e.off(name, fallback)
	if v == 0 {
		e.fail(name, "invalid duration")
	}
	return v
}

func (e *env) number(name, fallback string) int {
	v, err := strconv.Atoi(e.or(name, fallback))
	if err != nil || v <= 0 {
		e.fail(name, "must be a positive integer")
	}
	return v
}

func (e *env) list(name string) []json.RawMessage {
	var l []json.RawMessage
	if s := e.secret(name); s != "" && json.Unmarshal([]byte(s), &l) != nil {
		e.fail(name, "must be a JSON list")
	}
	return l
}

// words reads a list with commas or spaces in between.
func (e *env) words(name string) []string {
	return strings.FieldsFunc(e.get(name), func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
}

func (e *env) presets(name string) []Preset {
	s := e.secret(name)
	if s == "" {
		s = defaultPresets
	}
	var l []Preset
	if json.Unmarshal([]byte(s), &l) != nil {
		e.fail(name, "must be a JSON list of {name, tier}")
	}
	for _, p := range l {
		if p.Name == "" || p.Tier != "prod" && p.Tier != "non-prod" {
			e.fail(name, "every preset needs a name and tier prod|non-prod")
		}
	}
	return l
}

// url reads an address that Control 8 calls or sends people to. What comes back decides who signs in and what reaches production,
// so it must not be readable or changeable on the way.
func (e *env) url(name, fallback string) string {
	v := e.or(name, fallback)
	if v != "" && !private(v) {
		e.fail(name, "must be an https URL without credentials (http only for localhost and in-cluster .svc hosts)")
	}
	return v
}

// pipelines is url with the word off, which turns pipelines off.
func (e *env) pipelines(name, fallback string) string {
	if e.get(name) == "off" {
		return ""
	}
	return e.url(name, fallback)
}

// private reports whether traffic to the address stays private: https, or http that never leaves the machine or the cluster.
func private(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return false
	}
	h := u.Hostname()
	local := h == "localhost" || h == "127.0.0.1" || h == "::1" || strings.HasSuffix(h, ".svc") || strings.HasSuffix(h, ".svc.cluster.local")
	return u.Scheme == "https" || u.Scheme == "http" && local
}

// public reports whether anybody can have an account at a provider, so that signing in there says nothing about who somebody works for.
func public(issuer string) bool {
	return slices.Contains([]string{"https://accounts.google.com", "https://github.com/login/oauth", "https://gitlab.com"}, strings.TrimSuffix(issuer, "/"))
}

const homeFile = "/var/run/secrets/kubernetes.io/serviceaccount/namespace"

// home asks the cluster that this process runs in, if any.
func (e *env) home() string {
	b, err := e.read(homeFile)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// Load reads the configuration through getenv and readFile, which tests replace.
func Load(getenv func(string) string, readFile func(string) ([]byte, error)) (*Config, error) {
	e := &env{get: getenv, read: readFile}
	c := &Config{
		Listen:              e.or("C8_LISTEN", ":8000"),
		DataDir:             e.or("C8_DATA_DIR", "/var/lib/control8"),
		PublicURL:           strings.TrimRight(e.url("C8_PUBLIC_URL", ""), "/"),
		OIDCIssuer:          e.url("C8_OIDC_ISSUER", ""),
		OIDCClientID:        e.get("C8_OIDC_CLIENT_ID"),
		OIDCClientSecret:    e.secret("C8_OIDC_CLIENT_SECRET"),
		OIDCGroupsClaim:     e.or("C8_OIDC_GROUPS_CLAIM", "groups"),
		OIDCName:            e.or("C8_OIDC_NAME", "your company account"),
		OIDCScopes:          e.words("C8_OIDC_SCOPES"),
		OIDCOrganizations:   e.words("C8_OIDC_ORGANIZATION"),
		ProductCreatorGroup: e.get("C8_PRODUCT_CREATOR_GROUP"),
		BreakglassHash:      e.secret("C8_BREAKGLASS_HASH"),
		BootstrapAdminGrp:   e.get("C8_BOOTSTRAP_ADMIN_GROUP"),
		GrantMax:            e.duration("C8_GRANT_MAX", "4h"),
		GrantMaxCap:         e.duration("C8_GRANT_MAX_CAP", "24h"),
		Targets:             e.list("C8_TARGETS"),
		Tokens:              e.list("C8_TOKENS"),
		WebhookURL:          e.url("C8_WEBHOOK_URL", ""),
		WebhookSecret:       e.secret("C8_WEBHOOK_SECRET"),
		RegistryAuth:        e.secret("C8_REGISTRY_AUTH"),
		ScannerURL:          e.url("C8_SCANNER_URL", ""),
		ScannerToken:        e.secret("C8_SCANNER_TOKEN"),
		ScannerTimeout:      e.duration("C8_SCANNER_TIMEOUT", "30s"),
		GitURL:              e.url("C8_GIT_ARCHIVE_URL", ""),
		GitToken:            e.secret("C8_GIT_TOKEN"),
		GitWebURL:           strings.TrimRight(e.url("C8_GIT_WEB_URL", ""), "/"),
		GitPoll:             e.duration("C8_GIT_POLL", "1m"),
		LogsURL:             e.url("C8_LOGS_URL", ""),
		PipelineIssuer:      e.pipelines("C8_PIPELINE_ISSUER", "https://token.actions.githubusercontent.com"),
		RolloutTimeout:      e.duration("C8_ROLLOUT_TIMEOUT", "5m"),
		TargetCheck:         e.duration("C8_TARGET_CHECK", "30s"),
		InformerResync:      e.duration("C8_INFORMER_RESYNC", "10m"),
		DigestPoll:          e.off("C8_DIGEST_POLL", "15m"),
		DockerHost:          e.get("C8_DOCKER_HOST"),
		ParachuteURL:        e.get("C8_PARACHUTE_URL"),
		ParachuteToken:      e.secret("C8_PARACHUTE_TOKEN"),
		ParachutePoll:       e.duration("C8_PARACHUTE_POLL", "30s"),
		ParachuteScope:      e.or("C8_PARACHUTE_SCOPE", "control-8"),
		LogLevel:            e.or("C8_LOG_LEVEL", "info"),
		EventsReplay:        e.number("C8_EVENTS_REPLAY", "10000"),
		EventsMaxConns:      e.number("C8_EVENTS_MAX_CONNS", "500"),
		EventsHeartbeat:     e.duration("C8_EVENTS_HEARTBEAT", "15s"),
		EnvironmentPresets:  e.presets("C8_ENVIRONMENT_PRESETS"),
		Home:                e.home(),
	}
	if e.err == nil {
		e.check(c)
	}
	if e.err != nil {
		return nil, e.err
	}
	return c, nil
}

// check covers what depends on more than one variable. A webhook without a secret is refused because an empty key would make every
// signature forgeable.
func (e *env) check(c *Config) {
	switch {
	case c.PublicURL == "":
		e.fail("C8_PUBLIC_URL", "required absolute URL")
	case c.GrantMax > c.GrantMaxCap:
		e.fail("C8_GRANT_MAX", "must be <= C8_GRANT_MAX_CAP")
	case (c.OIDCIssuer != "") != (c.OIDCClientID != ""):
		e.fail("C8_OIDC_CLIENT_ID", "C8_OIDC_ISSUER and C8_OIDC_CLIENT_ID must be set together")
	case c.OIDCIssuer == "https://github.com":
		e.fail("C8_OIDC_ISSUER", "for GitHub this is https://github.com/login/oauth")
	case len(c.OIDCOrganizations) == 0 && public(c.OIDCIssuer):
		e.fail("C8_OIDC_ORGANIZATION", "required for Google, GitHub and gitlab.com, where anybody can have an account")
	case c.WebhookURL != "" && c.WebhookSecret == "":
		e.fail("C8_WEBHOOK_SECRET", "required when C8_WEBHOOK_URL is set")
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		e.fail("C8_LOG_LEVEL", "must be debug|info|warn|error")
	}
}

// FromOS loads the configuration of this process.
func FromOS() (*Config, error) { return Load(os.Getenv, os.ReadFile) }
