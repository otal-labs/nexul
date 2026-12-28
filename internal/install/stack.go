package install

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/otal-labs/nexul/internal/platform/osfile"
)

// installed is an existing install: the directory recorded in the config file and the .env inside it.
type installed struct {
	Dir string
	Env map[string]string
}

func (p *installed) intEnv(key string, fallback int) int {
	if p == nil {
		return fallback
	}
	n, err := strconv.Atoi(p.Env[key])
	if err != nil {
		return fallback
	}
	return n
}

// loadInstall reads the config file the last install wrote; nil, nil when this host has none.
func (h *Host) loadInstall() (*installed, error) {
	conf, err := readEnvFile(h.Paths.Config)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	dir := conf["NEXUL_DIR"]
	if dir == "" {
		return nil, fmt.Errorf("%s has no NEXUL_DIR", h.Paths.Config)
	}
	env, err := h.settingsIn(dir)
	if err != nil {
		return nil, err
	}
	return &installed{Dir: dir, Env: env}, nil
}

// settingsIn is the .env of the install in dir, or what its services hold of it when the file is gone: OpenObserve goes on
// with the password it first started with, whatever a new file says. Nil when there is neither.
func (h *Host) settingsIn(dir string) (map[string]string, error) {
	env, err := readEnvFile(filepath.Join(dir, ".env"))
	if !errors.Is(err, os.ErrNotExist) {
		return env, err
	}
	server, err := h.loadUnit(unitName(kindServer, ""))
	if err != nil || server == nil || server.Env["NEXUL_DB_PATH"] != filepath.Join(dir, "data", "nexul.db") {
		return nil, err
	}
	env = map[string]string{
		"NEXUL_PORT":          afterColon(server.Env["NEXUL_HTTP_ADDR"]),
		"NEXUL_LOGS_EMAIL":    server.Env["NEXUL_LOGS_EMAIL"],
		"NEXUL_LOGS_PASSWORD": server.Env["NEXUL_LOGS_PASSWORD"],
		"NEXUL_LOGS_TOKEN":    server.Env["NEXUL_OTLP_TOKEN"],
		"NEXUL_LOGS_PORT":     afterColon(server.Env["NEXUL_LOGS_URL"]),
		opTokenEnv:            server.Env[opTokenEnv],
	}
	logs, err := h.loadUnit(unitName(kindLogs, ""))
	if logs != nil {
		env["NEXUL_LOGS_GRPC_PORT"] = logs.Env["ZO_GRPC_PORT"]
	}
	maps.DeleteFunc(env, func(_, v string) bool { return v == "" })
	return env, err
}

func afterColon(address string) string { return address[strings.LastIndex(address, ":")+1:] }

// installAt is the install in dir: prev when it lives there, else whatever settings the directory already has.
func (h *Host) installAt(dir string, prev *installed) (*installed, error) {
	if prev != nil && prev.Dir == dir {
		return prev, nil
	}
	env, err := h.settingsIn(dir)
	if err != nil || env == nil {
		return nil, err
	}
	return &installed{Dir: dir, Env: env}, nil
}

// writeSettings creates the install directory's folders and writes its .env, keeping every secret and port already
// in it, and records the directory in the config file. On Linux the data and logs folders go to the nexul user the
// server and OpenObserve run as.
func (h *Host) writeSettings(ctx context.Context, o Options, prev *installed, tag string) (map[string]string, error) {
	if err := os.MkdirAll(o.Dir, 0o755); err != nil {
		return nil, fmt.Errorf("create %s: %w", o.Dir, err)
	}
	for _, sub := range []string{"data", "logs", "stacks"} {
		if err := os.MkdirAll(filepath.Join(o.Dir, sub), 0o750); err != nil {
			return nil, fmt.Errorf("create %s: %w", sub, err)
		}
	}
	env := map[string]string{}
	if prev != nil && prev.Dir == o.Dir && prev.Env != nil { // nil when the folder was deleted by hand
		env = prev.Env
	}
	env["NEXUL_VERSION"] = strings.TrimPrefix(tag, "v")
	env["NEXUL_PORT"] = strconv.Itoa(o.Port)
	env["NEXUL_LOGS_EMAIL"] = logsEmail
	if err := h.pickLogsPorts(env, o.Port); err != nil {
		return nil, err
	}
	// OpenObserve refuses to boot on a password that breaks its rule, so one that does was never in use.
	if !validLogsPassword(env["NEXUL_LOGS_PASSWORD"]) {
		env["NEXUL_LOGS_PASSWORD"] = randomPassword()
	}
	if env["NEXUL_LOGS_TOKEN"] == "" {
		env["NEXUL_LOGS_TOKEN"] = randomSecret()
	}
	if o.OnePasswordToken != "" {
		env[opTokenEnv] = o.OnePasswordToken
	}
	if err := writeEnvFile(filepath.Join(o.Dir, ".env"), env); err != nil {
		return nil, err
	}
	if h.GOOS == "linux" {
		if err := h.giveToServiceUser(ctx, filepath.Join(o.Dir, "data"), filepath.Join(o.Dir, "logs")); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(filepath.Dir(h.Paths.Config), 0o755); err != nil {
		return nil, fmt.Errorf("create %s: %w", filepath.Dir(h.Paths.Config), err)
	}
	return env, writeEnvFile(h.Paths.Config, map[string]string{"NEXUL_DIR": o.Dir})
}

// pickLogsPorts gives OpenObserve's HTTP and gRPC listeners free localhost ports, once: an install that has them
// keeps them, since its own OpenObserve is what holds them.
func (h *Host) pickLogsPorts(env map[string]string, webPort int) error {
	taken := map[string]bool{strconv.Itoa(webPort): true}
	for _, key := range []string{"NEXUL_LOGS_PORT", "NEXUL_LOGS_GRPC_PORT"} {
		if env[key] != "" && !taken[env[key]] {
			taken[env[key]] = true
			continue
		}
		for {
			port, err := h.LocalPort()
			if err != nil {
				return err
			}
			if !taken[strconv.Itoa(port)] {
				env[key] = strconv.Itoa(port)
				taken[env[key]] = true
				break
			}
		}
	}
	return nil
}

// waitHealthyFor polls the server until it reads its database, so the summary never points at a server still booting.
func (h *Host) waitHealthyFor(ctx context.Context, port int, u Unit, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	why := ""
	for {
		ready, reason, err := h.ready(ctx, port)
		if err != nil || ready {
			return err
		}
		if reason != "" {
			why = " (not ready: " + reason + ")"
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("the server did not answer on port %d%s; %s", port, why, h.logHint(u))
		case <-time.After(h.PollInterval):
		}
	}
}

// ready asks the server on port once; a release from before /readyz serves a page there, held to GET /.
func (h *Host) ready(ctx context.Context, port int) (ready bool, reason string, err error) {
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	status, answer, err := h.probe(ctx, base+"/readyz")
	if err != nil {
		return false, "", err
	}
	if status == http.StatusOK && answer.Ready {
		return true, "", nil
	}
	if status == http.StatusServiceUnavailable {
		return false, answer.Reason, nil
	}
	if status != http.StatusOK && status != http.StatusNotFound {
		return false, "", nil
	}
	status, _, err = h.probe(ctx, base+"/")
	return status == http.StatusOK, "", err
}

// waitSteady is waitHealthyFor for a server that also has to stay up: one that answers and then crashes, over and over,
// answers often enough to pass for a running one.
func (h *Host) waitSteady(ctx context.Context, port int, u Unit, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for answered := false; ; answered = true {
		err := h.waitHealthyFor(ctx, port, u, time.Until(deadline))
		if err == nil && h.staysUp(ctx, port, u) {
			return nil
		}
		if err != nil && !answered {
			return err
		}
		if err != nil || !time.Now().Before(deadline) {
			return fmt.Errorf("the server answered on port %d but did not stay up; %s", port, h.logHint(u))
		}
	}
}

// staysUp reports whether the server goes on answering for SteadyFor, as the process that answers now.
func (h *Host) staysUp(ctx context.Context, port int, u Unit) bool {
	ctx, cancel := context.WithTimeout(ctx, h.SteadyFor+10*time.Second) // one that takes the request and says nothing is not up
	defer cancel()
	pid, until := h.services().pid(ctx, u), time.Now().Add(h.SteadyFor)
	for left := h.SteadyFor; left > 0; left = time.Until(until) {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(min(left, h.PollInterval)):
		}
		if ready, _, err := h.ready(ctx, port); err != nil || !ready || h.services().pid(ctx, u) != pid {
			return false
		}
	}
	return true
}

// runningVersion is the release the server on port says it is, "" when none answers.
func (h *Host) runningVersion(ctx context.Context, port int) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/api/about", port), nil)
	if err != nil {
		return ""
	}
	resp, err := h.HTTP.Do(req)
	if err != nil {
		return ""
	}
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // read-only response body
	var about struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<10)).Decode(&about); err != nil || resp.StatusCode != http.StatusOK {
		return ""
	}
	return about.Version
}

// readiness is what GET /readyz answers; a page or an empty body reads as neither ready nor a reason.
type readiness struct {
	Ready  bool   `json:"ready"`
	Reason string `json:"reason"`
}

// probe GETs url and returns its status, 0 when nothing answered, with the readiness its body holds.
func (h *Host) probe(ctx context.Context, url string) (int, readiness, error) {
	var answer readiness
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, answer, err
	}
	resp, err := h.HTTP.Do(req)
	if err != nil {
		return 0, answer, nil // not up yet
	}
	defer func() { _ = resp.Body.Close() }()                              //nolint:errcheck // only the status and the body's first KiB matter
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<10)).Decode(&answer) //nolint:errcheck // a page is not JSON and leaves answer empty
	return resp.StatusCode, answer, nil
}

// logHint says where a unit's output goes on this OS.
func (h *Host) logHint(u Unit) string {
	if h.GOOS == "darwin" {
		return "see " + filepath.Join(h.Paths.Logs, u.Name+".log")
	}
	if h.GOOS == "windows" {
		return "see " + filepath.Join(u.Dir, "service.log")
	}
	return "see `journalctl -u " + u.Name + "`"
}

// checkPort refuses a port another program holds; the port this install already serves on is expected busy.
func (h *Host) checkPort(port int, prev *installed) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("port %d is out of range", port)
	}
	if prev.intEnv("NEXUL_PORT", 0) == port || h.PortFree(port) {
		return nil
	}
	return fmt.Errorf("port %d is already in use; pick another with --port", port)
}

// askPort re-asks until the answer is a free port or the port this install already uses.
func (h *Host) askPort(label string, def int, prev *installed) (int, error) {
	for {
		answer, err := h.prompt(label, strconv.Itoa(def))
		if err != nil {
			return 0, err
		}
		port, err := strconv.Atoi(answer)
		if err != nil || port < 1 || port > 65535 {
			h.printf("  %q is not a port number.\n", answer)
			continue
		}
		if prev.intEnv("NEXUL_PORT", 0) != port && !h.PortFree(port) {
			h.printf("  Port %d is already in use.\n", port)
			def = h.freePortAfter(port, def)
			continue
		}
		return port, nil
	}
}

// freePortAfter suggests the next free port once taken is busy, starting at 8080 for a privileged one; fallback
// stands when nothing nearby is free.
func (h *Host) freePortAfter(taken, fallback int) int {
	start := taken + 1
	if taken < 1024 {
		start = 8080
	}
	for port := start; port < start+100 && port <= 65535; port++ {
		if h.PortFree(port) {
			return port
		}
	}
	return fallback
}

func (h *Host) prompt(label, def string) (string, error) {
	h.printf("  %-18s [%s]: ", label, def)
	line, err := h.In.ReadString('\n')
	if err != nil && line == "" {
		return "", fmt.Errorf("read answer: %w", err)
	}
	if answer := strings.TrimSpace(line); answer != "" {
		return answer, nil
	}
	return def, nil
}

// readEnvFile parses KEY=VALUE lines, skipping blanks and comments.
func readEnvFile(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	env := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.HasPrefix(line, "#") {
			continue
		}
		env[strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	return env, nil
}

// writeEnvFile writes env sorted by key, readable by root only since it holds the logs credentials.
func writeEnvFile(path string, env map[string]string) error {
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(env)) {
		fmt.Fprintf(&b, "%s=%s\n", k, env[k])
	}
	if err := osfile.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// randomPassword meets OpenObserve's root password rule: upper and lower case, a digit and a special character. The
// special character is a dash, which no env file parser treats specially.
func randomPassword() string {
	s := randomSecret()
	return s[:12] + "-" + s[12:]
}

// validLogsPassword is OpenObserve's root password rule: 8 to 128 characters with a lower and an upper case letter, a
// digit and a special character.
func validLogsPassword(p string) bool {
	return len(p) >= 8 && len(p) <= 128 &&
		strings.ContainsFunc(p, unicode.IsLower) && strings.ContainsFunc(p, unicode.IsUpper) &&
		strings.ContainsFunc(p, unicode.IsDigit) &&
		strings.ContainsFunc(p, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// randomSecret is 24 characters mixing upper case, lower case and digits.
func randomSecret() string {
	for {
		s := rand.Text()[:12] + strings.ToLower(rand.Text()[:12])
		if strings.ContainsAny(s, "234567") && strings.ContainsAny(s, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") && strings.ContainsAny(s, "abcdefghijklmnopqrstuvwxyz") {
			return s
		}
	}
}
