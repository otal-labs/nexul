package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/osfile"
)

// claudeLockStale is the age past which Claude Code itself takes the lock on its settings over.
const claudeLockStale = 10 * time.Second

// claudeLockWait leaves an ask of the computer time to answer.
var claudeLockWait = 5 * time.Second

type rawObject = map[string]json.RawMessage

// askInSettings has the person's own nexul server in Claude Code's settings ask helper for its headers (ADR 0614), and is false where a
// run could still reach another server or be answered by another command.
func askInSettings(ctx context.Context, serverURL, helper string) (bool, error) {
	quoted, err := json.Marshal(helper)
	if err != nil {
		return false, fmt.Errorf("encode the helper: %w", err)
	}
	if old, err := readsOldSettings(); err != nil || old {
		return false, err
	}
	asks := false
	err = editNexulServer(ctx, func(settings, nexul rawObject) bool {
		asks = false
		current := textOf(nexul["headersHelper"])
		if serverURL == "" || textOf(nexul["type"]) != "http" || textOf(nexul["url"]) != serverURL || nexulInAProject(settings) || current != "" && !isOurHelper(current) {
			return false
		}
		asks = true
		if current == helper {
			return false
		}
		nexul["headersHelper"] = quoted
		return true
	})
	return asks && err == nil, err
}

// leaveSettings takes the helper that reads dir out of the person's settings again; their own headers were there all along.
func leaveSettings(ctx context.Context, dir string) error {
	return editNexulServer(ctx, func(_, nexul rawObject) bool {
		if !strings.HasSuffix(textOf(nexul["headersHelper"]), helperArgs(dir)) {
			return false
		}
		delete(nexul, "headersHelper")
		return true
	})
}

// textOf is the string raw holds, "" when there is none, and what is there as written when it is no string.
func textOf(raw json.RawMessage) string {
	var text string
	if len(raw) > 0 && json.Unmarshal(raw, &text) != nil {
		return string(raw)
	}
	return text
}

func isOurHelper(line string) bool { return strings.Contains(line, `" `+HeadersCommand+` "`) }

// nexulInAProject is whether a project's own settings name a nexul server, which Claude Code prefers to the person's.
func nexulInAProject(settings rawObject) bool {
	var projects map[string]struct {
		MCPServers rawObject `json:"mcpServers"`
	}
	if raw, ok := settings["projects"]; ok && json.Unmarshal(raw, &projects) != nil {
		return true
	}
	for _, p := range projects {
		if _, ok := p.MCPServers["nexul"]; ok {
			return true
		}
	}
	return false
}

// editNexulServer writes Claude Code's settings back if edit changed their nexul server, under the lock Claude Code takes for its own writes.
func editNexulServer(ctx context.Context, edit func(settings, nexul rawObject) bool) error {
	path, err := claudeSettingsPath()
	if err != nil {
		return err
	}
	// Claude Code locks beside a linked file and writes the one it points at.
	lock := path + ".lock"
	if path, err = filepath.EvalSymlinks(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find Claude's settings: %w", err)
	}
	// Read without the lock first: nearly every run finds nothing to change.
	if raw, err := editedSettings(path, edit); err != nil || raw == nil {
		return err
	}
	unlock, err := lockClaudeSettings(ctx, lock)
	if err != nil {
		return err
	}
	raw, err := editedSettings(path, edit)
	if err == nil && raw != nil {
		err = osfile.WriteFile(path, raw, 0o600)
	}
	if err = errors.Join(err, unlock()); err != nil {
		return fmt.Errorf("change Claude's settings: %w", err)
	}
	return nil
}

// editedSettings is the file at path as edit leaves it, nil when it changed nothing.
func editedSettings(path string, edit func(settings, nexul rawObject) bool) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read Claude's settings: %w", err)
	}
	var settings, servers, nexul rawObject
	if err := json.Unmarshal(raw, &settings); err != nil {
		return nil, fmt.Errorf("decode Claude's settings: %w", err)
	}
	if json.Unmarshal(settings["mcpServers"], &servers) != nil || json.Unmarshal(servers["nexul"], &nexul) != nil || nexul == nil {
		return nil, nil
	}
	if !edit(settings, nexul) {
		return nil, nil
	}
	if servers["nexul"], err = encodeRaw(nexul); err != nil {
		return nil, err
	}
	if settings["mcpServers"], err = encodeRaw(servers); err != nil {
		return nil, err
	}
	return encodeRaw(settings)
}

// encodeRaw keeps <, > and & as they are, unlike json.Marshal.
func encodeRaw(v rawObject) (json.RawMessage, error) {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, fmt.Errorf("encode Claude's settings: %w", err)
	}
	return out.Bytes(), nil
}

// lockClaudeSettings makes the folder Claude Code makes while it writes its settings, so neither loses the other's change.
func lockClaudeSettings(ctx context.Context, lock string) (func() error, error) {
	ctx, cancel := context.WithTimeout(ctx, claudeLockWait)
	defer cancel()
	for {
		err := os.Mkdir(lock, 0o700)
		if err == nil {
			return func() error { return os.Remove(lock) }, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, fmt.Errorf("lock Claude's settings: %w", err)
		}
		if info, err := os.Stat(lock); err == nil && time.Since(info.ModTime()) > claudeLockStale {
			if err := os.Remove(lock); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return nil, fmt.Errorf("take over a stale lock on Claude's settings: %w", err)
			}
			continue
		}
		select {
		case <-ctx.Done():
			return nil, errors.New("lock Claude's settings: Claude Code is still writing them")
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// readsOldSettings is whether Claude Code still keeps its settings in .config.json, which it reads instead of .claude.json.
func readsOldSettings() (bool, error) {
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return false, fmt.Errorf("find the home folder: %w", err)
		}
		dir = filepath.Join(home, ".claude")
	}
	_, err := os.Stat(filepath.Join(dir, ".config.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("look for Claude's older settings: %w", err)
	}
	return true, nil
}

func claudeSettingsPath() (string, error) {
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("find the home folder: %w", err)
		}
		dir = home
	}
	return filepath.Join(dir, ".claude.json"), nil
}
