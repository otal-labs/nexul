package runner

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/version"
)

// HeadersCommand is the runner binary's argument that makes it print the headers Claude Code reaches Nexul with and nothing
// else (ADR 0606).
const HeadersCommand = "mcp-headers"

// RunToken is one play run's own token, kept for the session its agent runs on.
type RunToken struct {
	ID      string    `json:"id"`
	Value   string    `json:"value"`
	Expires time.Time `json:"expires"`
}

// KeepsRunTokens is whether a runner of version v can hand a run's agent the run's own token.
func KeepsRunTokens(v string) bool { return v != "" && version.Newer(v, lastWithout0129) }

// runTokens is the folder a computer keeps the tokens of the runs going there in, one file a session: oldest first, since a
// run queued behind another on its session must not lend the first its token.
type runTokens struct{ dir string }

// runTokensMu is held over each read and write back of a session's file; one runner serves a computer.
var runTokensMu sync.Mutex

func (r runTokens) file(session string) string { return filepath.Join(r.dir, session+".json") }

// helper is the command Claude Code runs as it connects to Nexul, and again when a token of a run that is over is refused.
func (r runTokens) helper() (string, error) {
	exe, err := runnerExecutableFn()
	if err != nil {
		return "", fmt.Errorf("find the Nexul app's own binary: %w", err)
	}
	exe, dir := filepath.ToSlash(exe), filepath.ToSlash(r.dir)
	if strings.ContainsAny(exe+dir, "\"'$`\\!%") {
		return "", errors.New("the Nexul app's folder has a character in its name an agent's settings can't be given")
	}
	return `"` + exe + `" ` + HeadersCommand + ` "` + dir + `"`, nil
}

func (r runTokens) read(session string) ([]RunToken, error) {
	raw, err := os.ReadFile(r.file(session))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read a run's token: %w", err)
	}
	var kept []RunToken
	if err := json.Unmarshal(raw, &kept); err != nil {
		return nil, fmt.Errorf("decode a run's token: %w", err)
	}
	return slices.DeleteFunc(kept, func(t RunToken) bool { return !t.Expires.After(time.Now()) }), nil
}

func (r runTokens) write(session string, kept []RunToken) error {
	if len(kept) == 0 {
		if err := os.Remove(r.file(session)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove a run's token: %w", err)
		}
		return nil
	}
	raw, err := json.Marshal(kept)
	if err != nil {
		return fmt.Errorf("encode a run's token: %w", err)
	}
	// Written aside and moved in, so the agent's helper never reads half a file.
	tmp := r.file(session) + ".new"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return fmt.Errorf("write a run's token: %w", err)
	}
	if err := os.Rename(tmp, r.file(session)); err != nil {
		return fmt.Errorf("write a run's token: %w", err)
	}
	return nil
}

// put adds t to the session's tokens and lets go of every one that is neither t nor among going.
func (r runTokens) put(session string, t RunToken, going []string) error {
	runTokensMu.Lock()
	defer runTokensMu.Unlock()
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		return fmt.Errorf("make the folder of runs' tokens: %w", err)
	}
	if err := r.keepOnly(append(slices.Clone(going), t.ID)); err != nil {
		return err
	}
	kept, err := r.read(session)
	if err != nil {
		return err
	}
	kept = slices.DeleteFunc(kept, func(k RunToken) bool { return k.ID == t.ID })
	return r.write(session, append(kept, t))
}

// keep removes every token but those with ids: one revoked while the computer was away is never named again.
func (r runTokens) keep(ids []string) error {
	runTokensMu.Lock()
	defer runTokensMu.Unlock()
	return r.keepOnly(ids)
}

func (r runTokens) keepOnly(ids []string) error {
	entries, err := os.ReadDir(r.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the folder of runs' tokens: %w", err)
	}
	var errs []error
	for _, e := range entries {
		session, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok {
			continue
		}
		kept, err := r.read(session)
		if err != nil {
			// Unreadable, it would stop every call of its thread for good; a going run's is put back with its next turn.
			errs = append(errs, r.write(session, nil))
			continue
		}
		errs = append(errs, r.write(session, slices.DeleteFunc(kept, func(t RunToken) bool { return !slices.Contains(ids, t.ID) })))
	}
	return errors.Join(errs...)
}

// AnswerHeaders is the helper: it writes the headers the agent of session reaches Nexul with, the going run's own token or,
// with no run going there, the person's as set up in Claude's own settings for the Nexul at serverURL. A run's token that can't be read is an error,
// never the person's instead.
func AnswerHeaders(dir, session, serverURL string, out io.Writer) error {
	headers := map[string]string{}
	if plainName(session) {
		kept, err := runTokens{dir: dir}.read(session)
		if err != nil {
			return err
		}
		if len(kept) > 0 {
			headers["Authorization"] = "Bearer " + kept[0].Value
		}
	}
	if len(headers) == 0 {
		own, err := ownHeaders(serverURL)
		if err != nil {
			return err
		}
		headers = own
		if plainName(session) && len(own) > 0 {
			headers[mcptool.ThreadHeader] = session
		}
	}
	if err := json.NewEncoder(out).Encode(headers); err != nil {
		return fmt.Errorf("write the headers: %w", err)
	}
	return nil
}

// ownHeaders are those of the nexul server in Claude Code's own settings, which setting the computer up writes. A computer set
// up for another Nexul since holds that one's token there, which this one must never be sent.
func ownHeaders(serverURL string) (map[string]string, error) {
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("find the home folder: %w", err)
		}
		dir = home
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".claude.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read Claude's settings: %w", err)
	}
	var settings struct {
		MCPServers struct {
			Nexul struct {
				URL     string            `json:"url"`
				Headers map[string]string `json:"headers"`
			} `json:"nexul"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(raw, &settings); err != nil {
		return nil, fmt.Errorf("decode Claude's settings: %w", err)
	}
	if settings.MCPServers.Nexul.Headers == nil || serverURL == "" || settings.MCPServers.Nexul.URL != serverURL {
		return map[string]string{}, nil
	}
	return settings.MCPServers.Nexul.Headers, nil
}
