package config

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/redact"
	"github.com/otal-labs/nexul/internal/platform/secretref"
)

type Config struct {
	DBPath   string
	HTTPAddr string
	LogLevel string
	// AuthSecret signs sessions and derives the at-rest key; NEXUL_AUTH_SECRET, else generated once into <db dir>/auth-secret.
	AuthSecret string
	SPAOrigin  string
	// DevLogin bypasses GitHub OAuth with a fixed local session; must stay unset in production.
	DevLogin bool
	// OTLPEndpoint is the OTLP/HTTP base URL logs are shipped to (e.g. http://openobserve:5080/api/default); empty keeps logs on stderr only.
	OTLPEndpoint string
	OTLPUser     string
	OTLPToken    string
	// LogsURL is the local log store's base URL (NEXUL_LOGS_URL); when set the server proxies /openobserve/ to it.
	LogsURL *url.URL
	// LogsEmail and LogsPassword (NEXUL_LOGS_EMAIL, NEXUL_LOGS_PASSWORD) are the login the server reads the log store with.
	LogsEmail    string
	LogsPassword string
	// Local marks a desktop install (NEXUL_LOCAL), where first run stays on http://localhost instead of a domain.
	Local bool
	// SiteURL (NEXUL_SITE_URL) serves the install scripts a computer's command fetches; empty is nexul.io. For testing
	// an instance against its own build.
	SiteURL string
	// ReleaseURL (NEXUL_RELEASE_URL) is where those scripts download the release from; empty is GitHub's.
	ReleaseURL string
	// OnePasswordToken (OP_SERVICE_ACCOUNT_TOKEN) is the service account token the server resolves its own connector and sign-in
	// secrets with; empty means no secrets manager is configured.
	OnePasswordToken string
	// TrustedProxies (NEXUL_TRUSTED_PROXIES) are the IPs and CIDR ranges of the instance's own proxies, whose
	// X-Forwarded-For names the client; empty trusts no header.
	TrustedProxies []netip.Prefix
}

// DBPath is where the database is, for a command that reads nothing else: Load makes the folder and an auth secret in it.
func DBPath() string { return envOrDefault("NEXUL_DB_PATH", "./data/nexul.db") }

func Load() (*Config, error) {
	cfg := &Config{
		DBPath:     DBPath(),
		HTTPAddr:   envOrDefault("NEXUL_HTTP_ADDR", ":8080"),
		LogLevel:   envOrDefault("NEXUL_LOG_LEVEL", "info"),
		AuthSecret: os.Getenv("NEXUL_AUTH_SECRET"),
		SPAOrigin:  envOrDefault("NEXUL_SPA_ORIGIN", ""),
		DevLogin:   os.Getenv("NEXUL_DEV_LOGIN") == "true",

		OTLPEndpoint: os.Getenv("NEXUL_OTLP_ENDPOINT"),
		OTLPUser:     os.Getenv("NEXUL_OTLP_USER"),
		OTLPToken:    os.Getenv("NEXUL_OTLP_TOKEN"),
		LogsEmail:    os.Getenv("NEXUL_LOGS_EMAIL"),
		LogsPassword: os.Getenv("NEXUL_LOGS_PASSWORD"),
		SiteURL:      os.Getenv("NEXUL_SITE_URL"),
		ReleaseURL:   os.Getenv("NEXUL_RELEASE_URL"),

		OnePasswordToken: os.Getenv("OP_SERVICE_ACCOUNT_TOKEN"),
	}
	// The token leaves the environment once read, so no process the server starts inherits it.
	if err := os.Unsetenv("OP_SERVICE_ACCOUNT_TOKEN"); err != nil {
		return nil, fmt.Errorf("clear OP_SERVICE_ACCOUNT_TOKEN from the environment: %w", err)
	}
	if kind, _ := secretref.Parse(cfg.AuthSecret); kind != secretref.Literal {
		return nil, errors.New("NEXUL_AUTH_SECRET is a secret reference, but the bootstrap secret must stay a local value: it signs sessions and derives the key every stored secret is sealed with, so the server cannot start waiting on a secrets manager (ADR 0183); set a literal value, or unset it and one is generated")
	}
	if err := logging.CheckLevel(cfg.LogLevel); err != nil {
		return nil, err
	}
	if err := checkHTTPURL("NEXUL_OTLP_ENDPOINT", cfg.OTLPEndpoint); err != nil {
		return nil, err
	}
	logsURL, err := parseLogsURL(os.Getenv("NEXUL_LOGS_URL"))
	if err != nil {
		return nil, err
	}
	cfg.LogsURL = logsURL
	if cfg.TrustedProxies, err = httpx.ParseTrustedProxies(os.Getenv("NEXUL_TRUSTED_PROXIES")); err != nil {
		return nil, fmt.Errorf("NEXUL_TRUSTED_PROXIES: %w", err)
	}
	if cfg.Local, err = parseOptionalBool("NEXUL_LOCAL"); err != nil {
		return nil, err
	}
	// The folder also holds the backups and enrollment codes, and SQLite will not create it.
	if err := os.MkdirAll(filepath.Dir(cfg.DBPath), 0o755); err != nil {
		return nil, fmt.Errorf("NEXUL_DB_PATH %q: create its folder: %w", cfg.DBPath, err)
	}
	if cfg.AuthSecret == "" {
		secret, err := loadOrCreateSecret(filepath.Join(filepath.Dir(cfg.DBPath), "auth-secret"))
		if err != nil {
			return nil, err
		}
		cfg.AuthSecret = secret
	}
	return cfg, nil
}

func parseLogsURL(raw string) (*url.URL, error) {
	if raw == "" {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("NEXUL_LOGS_URL: %w", err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("NEXUL_LOGS_URL %q: want an http(s)://host:port URL", raw)
	}
	return u, nil
}

// checkHTTPURL refuses a set value that is not an http(s) URL with a host; empty means the setting is off.
func checkHTTPURL(key, raw string) error {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%s %q: want an http(s)://host URL", key, raw)
	}
	return nil
}

func parseOptionalBool(key string) (bool, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return false, nil
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%s %q: want 1, true, 0 or false", key, raw)
	}
	return v, nil
}

// loadOrCreateSecret reads the secret at path, generating and persisting one (0600) when the file is absent or empty.
func loadOrCreateSecret(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("read auth secret %s: %w", path, err)
	}
	if s := strings.TrimSpace(string(b)); s != "" {
		redact.Learn(s)
		return s, nil
	}
	secret := crypto.RandomHex(32)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", fmt.Errorf("create auth secret dir: %w", err)
	}
	if err := os.WriteFile(path, []byte(secret+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("write auth secret %s: %w", path, err)
	}
	redact.Learn(secret)
	return secret, nil
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
