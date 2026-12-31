package runner

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// authOf runs the helper for a session as Claude Code does and returns the Authorization it is given.
func authOf(t *testing.T, r runTokens, session string) string {
	t.Helper()
	var out bytes.Buffer
	require.NoError(t, AnswerHeaders(r.dir, session, nexulURL, &out))
	var headers map[string]string
	require.NoError(t, json.Unmarshal(out.Bytes(), &headers))
	return headers["Authorization"]
}

// ownSettings points Claude's settings at a folder of the test's holding raw, or at an empty one.
func ownSettings(t *testing.T, raw string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	if raw != "" {
		require.NoError(t, os.WriteFile(filepath.Join(dir, ".claude.json"), []byte(raw), 0o600))
	}
}

const nexulURL = "https://nexul.example.com/mcp"

const personsNexul = `{"mcpServers":{"nexul":{"type":"http","url":"https://nexul.example.com/mcp","headers":{"Authorization":"Bearer person"}}}}`

func TestAnswerHeaders_ARunsTokenThatCantBeReadIsNeverThePersons(t *testing.T) {
	ownSettings(t, personsNexul)
	r := runTokens{dir: t.TempDir()}
	require.NoError(t, os.WriteFile(r.file("s-1"), []byte("half a fi"), 0o600))
	assert.Equal(t, "Bearer unreadable", authOf(t, r, "s-1"), "a helper that failed would leave Claude Code the person's")
}

func TestAnswerHeaders_EachSessionHasItsOldestGoingRunsTokenAndThePersonsOnceOver(t *testing.T) {
	ownSettings(t, personsNexul)
	r := runTokens{dir: filepath.Join(t.TempDir(), "c-1")}
	token := func(id string) RunToken { return RunToken{ID: id, Value: id, Expires: time.Now().Add(time.Hour)} }
	assert.Equal(t, "Bearer person", authOf(t, r, "s-1"), "a person's own thread")
	require.NoError(t, r.keep(nil), "nothing was ever kept")

	require.NoError(t, r.put("s-1", token("t-1"), nil))
	require.NoError(t, r.put("s-1", token("t-2"), []string{"t-1"}))
	require.NoError(t, r.put("s-2", token("t-3"), []string{"t-1", "t-2"}))
	assert.Equal(t, "Bearer t-1", authOf(t, r, "s-1"), "the run queued behind it doesn't lend it its name")
	assert.Equal(t, "Bearer t-3", authOf(t, r, "s-2"))
	assert.Equal(t, "Bearer person", authOf(t, r, "../c-1/s-1"))
	info, err := os.Stat(r.file("s-1"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	require.NoError(t, r.keep([]string{"t-2"}))
	assert.Equal(t, "Bearer t-2", authOf(t, r, "s-1"))
	assert.Equal(t, "Bearer person", authOf(t, r, "s-2"))
	entries, err := os.ReadDir(r.dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1)

	require.NoError(t, r.put("s-1", token("t-4"), []string{}))
	assert.Equal(t, "Bearer t-4", authOf(t, r, "s-1"), "one revoked while the computer was away never stands before the next run's")
	require.NoError(t, r.put("s-3", RunToken{ID: "t-5", Value: "t-5", Expires: time.Now().Add(-time.Second)}, []string{"t-4"}))
	assert.Equal(t, "Bearer person", authOf(t, r, "s-3"), "one left past its end")
}

func TestAnswerHeaders_ThePersonsTokenNamesItsThread(t *testing.T) {
	ownSettings(t, personsNexul)
	r := runTokens{dir: t.TempDir()}
	var out bytes.Buffer
	require.NoError(t, AnswerHeaders(r.dir, "s-1", nexulURL, &out))
	assert.JSONEq(t, `{"Authorization":"Bearer person","X-Nexul-Thread":"s-1"}`, out.String())
}

func TestRunTokens_OneThatCantBeReadIsLetGo(t *testing.T) {
	ownSettings(t, personsNexul)
	r := runTokens{dir: t.TempDir()}
	require.NoError(t, os.WriteFile(r.file("s-1"), []byte("half a fi"), 0o600))
	require.NoError(t, r.put("s-1", RunToken{ID: "t-1", Value: "t-1", Expires: time.Now().Add(time.Hour)}, nil))
	assert.Equal(t, "Bearer t-1", authOf(t, r, "s-1"))
}

func TestAnswerHeaders_APersonWithNoNexulServerSendsNone(t *testing.T) {
	for _, raw := range []string{"", "{}", `{"mcpServers":{"other":{}}}`} {
		ownSettings(t, raw)
		assert.Empty(t, authOf(t, runTokens{dir: t.TempDir()}, "s-1"), raw)
	}
}

// TestAnswerHeaders_OneNexulIsNeverSentAnothersToken: a copy of the provider keeps the address of the Nexul that made it, and the
// person's settings hold the token of whichever Nexul the computer was set up for last.
func TestAnswerHeaders_OneNexulIsNeverSentAnothersToken(t *testing.T) {
	ownSettings(t, personsNexul)
	for _, other := range []string{"https://other.example.com/mcp", "https://nexul.example.com/mcp/", ""} {
		var out bytes.Buffer
		require.NoError(t, AnswerHeaders(t.TempDir(), "s-1", other, &out))
		assert.JSONEq(t, `{}`, out.String(), other)
	}
}

func TestRunTokens_NeedANewEnoughRunnerAndAWholeAsk(t *testing.T) {
	assert.False(t, KeepsRunTokens(""))
	assert.False(t, KeepsRunTokens("v0.3.128-beta"))
	assert.True(t, KeepsRunTokens("v0.3.129-beta"))
	for why, ask := range map[string]RunRules{
		"no session": {Action: RunTokensPut, Computer: "c-1", Token: &RunToken{ID: "t", Value: "v"}},
		"no token":   {Action: RunTokensPut, Computer: "c-1", Session: "s-1"},
		"no value":   {Action: RunTokensPut, Computer: "c-1", Session: "s-1", Token: &RunToken{ID: "t"}},
	} {
		require.Error(t, (&Frame{Type: FrameRunRules, ID: "x", RunRules: &ask}).Validate(), why)
	}
}
