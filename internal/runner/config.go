package runner

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/logging"
)

// RunnerConfig is the host binary's environment configuration, validated before the client dials.
type RunnerConfig struct {
	// ServerURL is the instance's http(s):// base (NEXUL_SERVER_URL); the WebSocket URL derives from it.
	ServerURL string
	// CredentialFile holds the runner's own credential (NEXUL_CREDENTIAL_FILE), written by `nexul install`.
	CredentialFile string
	Credential     string
	// EnrollCodeFile, when the credential file does not exist yet, holds a code to enroll with on first start
	// (NEXUL_ENROLL_CODE_FILE); only dev stacks set it, since `nexul install` enrolls everywhere else.
	EnrollCodeFile string
	// EnrollWait bounds how long a first start waits for the code file and the server to answer.
	EnrollWait time.Duration
	// Name is the runner's unit name (NEXUL_RUNNER_NAME), used only to uninstall itself once removed.
	Name string
	// StackRoot is where checkouts live when a job names no stack root of its own (NEXUL_STACK_ROOT).
	StackRoot string
	// Ctl is the `nexul` command the runner upgrades and uninstalls itself through (NEXUL_CTL).
	Ctl      string
	LogLevel string
	// GitToken authenticates private repo clones for repo-driven builds; optional so a fresh install's instance runner still starts.
	GitToken          string
	HeartbeatInterval time.Duration
	ConnectTimeout    time.Duration
	BackoffBase       time.Duration
	BackoffMax        time.Duration
	// Mode is "personal" for a runner on a person's own computer (NEXUL_RUNNER_MODE, ADR 0146), empty otherwise.
	Mode string
	// T3Home is T3 Code's base directory (T3CODE_HOME, else ~/.t3), where a personal runner finds its port.
	T3Home string
	// T3Supervised is set by `nexul run computer` (NEXUL_T3_SUPERVISED), which restarts T3 Code itself.
	T3Supervised bool
	// Shell is NEXUL_SHELL: "off" when a computer turned shell jobs off (`nexul shell off` or `--no-shell`), "on" when a
	// machine's runner was installed with `--allow-shell` or `nexul shell on <runner>` ran there.
	Shell string
	// SecretCheckInterval is how often the runner re-reads the secrets of its stacks (NEXUL_SECRET_CHECK_INTERVAL); 0 is off.
	SecretCheckInterval time.Duration
}

// ModePersonal is NEXUL_RUNNER_MODE for a runner on a person's own computer.
const ModePersonal = "personal"

// ShellAllowed is whether the runner's own opt-in lets it run shell jobs: on a computer unless turned off, on a machine
// only once its operator turned them on, which the server can never do (ADR 0209).
func (c *RunnerConfig) ShellAllowed() bool {
	if c.Mode == ModePersonal {
		return c.Shell != "off"
	}
	return c.Shell == "on"
}

// LoadRunnerConfig reads the runner env vars and its credential file; a deliberate break from config.Load since
// it's a separate binary.
func LoadRunnerConfig() (*RunnerConfig, error) {
	cfg := &RunnerConfig{
		ServerURL:         os.Getenv("NEXUL_SERVER_URL"),
		CredentialFile:    os.Getenv("NEXUL_CREDENTIAL_FILE"),
		EnrollCodeFile:    os.Getenv("NEXUL_ENROLL_CODE_FILE"),
		EnrollWait:        5 * time.Minute,
		Name:              os.Getenv("NEXUL_RUNNER_NAME"),
		StackRoot:         os.Getenv("NEXUL_STACK_ROOT"),
		Ctl:               envOrDefault("NEXUL_CTL", "nexul"),
		LogLevel:          envOrDefault("NEXUL_LOG_LEVEL", "info"),
		GitToken:          os.Getenv("NEXUL_GIT_TOKEN"),
		HeartbeatInterval: envDuration("NEXUL_RUNNER_HEARTBEAT", 10*time.Second),
		ConnectTimeout:    envDuration("NEXUL_RUNNER_CONNECT_TIMEOUT", 10*time.Second),
		BackoffBase:       envDuration("NEXUL_RUNNER_BACKOFF_BASE", time.Second),
		BackoffMax:        envDuration("NEXUL_RUNNER_BACKOFF_MAX", 30*time.Second),
		Mode:              os.Getenv("NEXUL_RUNNER_MODE"),
		T3Home:            envOrDefault("T3CODE_HOME", defaultT3Home()),
		T3Supervised:      os.Getenv("NEXUL_T3_SUPERVISED") != "",
		Shell:             os.Getenv("NEXUL_SHELL"),
	}
	if err := logging.CheckLevel(cfg.LogLevel); err != nil {
		return nil, err
	}
	interval, err := ParseSecretCheckInterval(os.Getenv("NEXUL_SECRET_CHECK_INTERVAL"))
	if err != nil {
		return nil, err
	}
	cfg.SecretCheckInterval = interval
	if cfg.CredentialFile == "" {
		return cfg, nil
	}
	b, err := os.ReadFile(cfg.CredentialFile)
	if errors.Is(err, fs.ErrNotExist) && cfg.EnrollCodeFile != "" {
		return cfg, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read NEXUL_CREDENTIAL_FILE: %w", err)
	}
	cfg.Credential = strings.TrimSpace(string(b))
	return cfg, nil
}

// Validate checks every required field and fail-fast invariants.
func (c *RunnerConfig) Validate() error {
	if c.ServerURL == "" {
		return fmt.Errorf("NEXUL_SERVER_URL is required")
	}
	u, err := url.Parse(c.ServerURL)
	if err != nil {
		return fmt.Errorf("NEXUL_SERVER_URL %q: %w", c.ServerURL, err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("NEXUL_SERVER_URL must be an http:// or https:// URL, got %q", c.ServerURL)
	}
	if c.Credential == "" {
		return fmt.Errorf("NEXUL_CREDENTIAL_FILE is required and must hold the runner's credential")
	}
	if c.Name == "" {
		return fmt.Errorf("NEXUL_RUNNER_NAME is required")
	}
	if c.HeartbeatInterval <= 0 {
		return fmt.Errorf("NEXUL_RUNNER_HEARTBEAT must be positive")
	}
	if c.ConnectTimeout <= 0 {
		return fmt.Errorf("NEXUL_RUNNER_CONNECT_TIMEOUT must be positive")
	}
	if c.BackoffBase <= 0 || c.BackoffMax < c.BackoffBase {
		return fmt.Errorf("NEXUL_RUNNER_BACKOFF_BASE must be positive and <= BACKOFF_MAX")
	}
	if c.Mode != "" && c.Mode != ModePersonal {
		return fmt.Errorf("NEXUL_RUNNER_MODE must be empty or %q, got %q", ModePersonal, c.Mode)
	}
	return nil
}

// WSURL is the runner endpoint under ServerURL: ws(s)://<host>[<path>]/ws/runner. Call after Validate.
func (c *RunnerConfig) WSURL() string {
	return c.wsPath("/ws/runner")
}

// StreamURL is the base a relayed stream opens under: ws(s)://<host>[<path>]/api/runners/streams. Call after Validate.
func (c *RunnerConfig) StreamURL() string {
	return c.wsPath("/api/runners/streams")
}

func (c *RunnerConfig) wsPath(path string) string {
	u, err := url.Parse(c.ServerURL)
	if err != nil {
		return ""
	}
	u.Scheme = strings.Replace(u.Scheme, "http", "ws", 1)
	u.Path = strings.TrimRight(u.Path, "/") + path
	u.RawQuery, u.Fragment = "", ""
	return u.String()
}

// T3InstallingFile is the installer's T3 Code marker, beside the credential; "" for a runner with no credential file.
func (c *RunnerConfig) T3InstallingFile() string {
	if c.CredentialFile == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(c.CredentialFile), T3InstallingMarker)
}

// StateDir is the runner's own directory, beside its credential, where it keeps the secret check's files; "" for a
// runner with no credential file.
func (c *RunnerConfig) StateDir() string {
	if c.CredentialFile == "" {
		return ""
	}
	return filepath.Dir(c.CredentialFile)
}

// UnfinishedBuildsDir is where the runner notes the builds it has under way, by its own name: runners may share a directory.
// "" for a runner with no directory, and for a personal one, which builds for nobody.
func (c *RunnerConfig) UnfinishedBuildsDir() string {
	if c.StateDir() == "" || c.Mode == ModePersonal {
		return ""
	}
	return filepath.Join(c.StateDir(), "unfinished-builds", c.Name)
}

// UnfinishedSwapsDir is where the runner notes the compose swaps it has under way, as UnfinishedBuildsDir does builds.
func (c *RunnerConfig) UnfinishedSwapsDir() string {
	if c.StateDir() == "" || c.Mode == ModePersonal {
		return ""
	}
	return filepath.Join(c.StateDir(), "unfinished-swaps", c.Name)
}

// defaultT3Home is T3 Code's own default base directory, ~/.t3.
func defaultT3Home() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".t3")
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envDuration(key string, fallback time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(strings.TrimSpace(v))
	if err != nil {
		return fallback
	}
	return d
}
