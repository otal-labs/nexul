package runner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const tokenHelper = `"/opt/nexul/runner" mcp-headers "/t/c-1"`

func settingsFile(t *testing.T) string {
	t.Helper()
	path, err := claudeSettingsPath()
	require.NoError(t, err)
	return path
}

func readSettings(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(settingsFile(t))
	require.NoError(t, err)
	return string(raw)
}

func TestAskInSettings_AddsTheHelperBesideThePersonsHeadersAndTakesItOutAgain(t *testing.T) {
	const before = `{"big":12345678901234567890,"text":"a <b> & c","mcpServers":{"other":{"command":"x"},"nexul":{"type":"http","url":"https://nexul.example.com/mcp","headers":{"Authorization":"Bearer person"}}}}`
	ownSettings(t, before)

	asks, err := askInSettings(t.Context(), nexulURL, tokenHelper)
	require.NoError(t, err)
	assert.True(t, asks)
	after := readSettings(t)
	assert.Contains(t, after, `"big": 12345678901234567890`)
	assert.Contains(t, after, `"a <b> & c"`)
	var settings struct {
		MCPServers map[string]struct {
			Command, HeadersHelper string
			Headers                map[string]string
		}
	}
	require.NoError(t, json.Unmarshal([]byte(after), &settings))
	assert.Equal(t, tokenHelper, settings.MCPServers["nexul"].HeadersHelper)
	assert.Equal(t, "Bearer person", settings.MCPServers["nexul"].Headers["Authorization"], "what they have once the app is gone")
	assert.Equal(t, "x", settings.MCPServers["other"].Command)
	info, err := os.Stat(settingsFile(t))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	assert.NoDirExists(t, settingsFile(t)+".lock")

	old := time.Now().Add(-time.Hour)
	require.NoError(t, os.Chtimes(settingsFile(t), old, old))
	asks, err = askInSettings(t.Context(), nexulURL, tokenHelper)
	require.NoError(t, err)
	assert.True(t, asks)
	info, err = os.Stat(settingsFile(t))
	require.NoError(t, err)
	assert.WithinDuration(t, old, info.ModTime(), time.Second, "a later run writes nothing")

	require.NoError(t, leaveSettings(t.Context(), "/t/c-2"))
	assert.Equal(t, after, readSettings(t), "another Nexul's helper stays")
	require.NoError(t, leaveSettings(t.Context(), "/t/c-1"))
	assert.JSONEq(t, before, readSettings(t))
}

func TestAskInSettings_AMovedAppReplacesItsOwnHelper(t *testing.T) {
	ownSettings(t, personsNexul)
	for _, helper := range []string{tokenHelper, `"/new/runner" mcp-headers "/t/c-9"`} {
		asks, err := askInSettings(t.Context(), nexulURL, helper)
		require.NoError(t, err)
		assert.True(t, asks)
	}
	assert.Contains(t, readSettings(t), `/new/runner`)
	assert.NotContains(t, readSettings(t), `/opt/nexul/runner`)
}

func TestAskInSettings_LeavesSettingsItCantCarryARunIn(t *testing.T) {
	for why, raw := range map[string]string{
		"no settings":            "",
		"no servers":             `{}`,
		"no nexul":               `{"mcpServers":{"other":{}}}`,
		"another Nexul":          `{"mcpServers":{"nexul":{"type":"http","url":"https://other.example.com/mcp"}}}`,
		"another transport":      `{"mcpServers":{"nexul":{"type":"sse","url":"https://nexul.example.com/mcp"}}}`,
		"a helper of the person": `{"mcpServers":{"nexul":{"type":"http","url":"https://nexul.example.com/mcp","headersHelper":"mine.sh"}}}`,
		"a helper of no kind":    `{"mcpServers":{"nexul":{"type":"http","url":"https://nexul.example.com/mcp","headersHelper":["mine.sh"]}}}`,
		"a project's own nexul":  `{"projects":{"/srv/app":{"mcpServers":{"nexul":{}}}},"mcpServers":{"nexul":{"type":"http","url":"https://nexul.example.com/mcp"}}}`,
	} {
		ownSettings(t, raw)
		asks, err := askInSettings(t.Context(), nexulURL, tokenHelper)
		require.NoError(t, err, why)
		assert.False(t, asks, why)
		if raw != "" {
			assert.Equal(t, raw, readSettings(t), why)
		}
	}
	ownSettings(t, `{"mcpServers":`)
	asks, err := askInSettings(t.Context(), nexulURL, tokenHelper)
	require.Error(t, err)
	assert.False(t, asks)
}

func TestAskInSettings_WaitsForClaudeCodesLockAndTakesAStaleOneOver(t *testing.T) {
	was := claudeLockWait
	claudeLockWait = 60 * time.Millisecond
	t.Cleanup(func() { claudeLockWait = was })
	ownSettings(t, personsNexul)
	lock := settingsFile(t) + ".lock"
	require.NoError(t, os.Mkdir(lock, 0o700))

	asks, err := askInSettings(t.Context(), nexulURL, tokenHelper)
	require.ErrorContains(t, err, "still writing")
	assert.False(t, asks)
	assert.Equal(t, personsNexul, readSettings(t))
	assert.DirExists(t, lock)

	old := time.Now().Add(-time.Minute)
	require.NoError(t, os.Chtimes(lock, old, old))
	asks, err = askInSettings(t.Context(), nexulURL, tokenHelper)
	require.NoError(t, err)
	assert.True(t, asks)
	assert.NoDirExists(t, lock)
}

func TestAskInSettings_ALinkedFileStaysALink(t *testing.T) {
	ownSettings(t, "")
	real := filepath.Join(t.TempDir(), "claude.json")
	require.NoError(t, os.WriteFile(real, []byte(personsNexul), 0o600))
	require.NoError(t, os.Symlink(real, settingsFile(t)))
	was := claudeLockWait
	claudeLockWait = 60 * time.Millisecond
	t.Cleanup(func() { claudeLockWait = was })
	lock := settingsFile(t) + ".lock"
	require.NoError(t, os.Mkdir(lock, 0o700))
	_, err := askInSettings(t.Context(), nexulURL, tokenHelper)
	require.ErrorContains(t, err, "still writing", "Claude Code locks beside the link")
	require.NoError(t, os.Remove(lock))
	asks, err := askInSettings(t.Context(), nexulURL, tokenHelper)
	require.NoError(t, err)
	assert.True(t, asks)
	target, err := os.Readlink(settingsFile(t))
	require.NoError(t, err)
	assert.Equal(t, real, target)
}

func TestAskInSettings_NotWhereClaudeCodeReadsItsOlderFile(t *testing.T) {
	ownSettings(t, personsNexul)
	require.NoError(t, os.WriteFile(filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), ".config.json"), []byte("{}"), 0o600))
	asks, err := askInSettings(t.Context(), nexulURL, tokenHelper)
	require.NoError(t, err)
	assert.False(t, asks)
	assert.Equal(t, personsNexul, readSettings(t))
}
