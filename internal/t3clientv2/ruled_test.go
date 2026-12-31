package t3clientv2

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

var testHook = harness.Hook{Command: `[ ! -f "/r/$T3CODE_THREAD_ID.rules" ] || "/home/alice/nexul/runner" check-tool-call "/r" || exit 2`, Shell: "bash"}

func TestRuledInstance_RefusesAProviderItCantHold(t *testing.T) {
	for name, own := range map[string]providerInstance{
		"another agent":       {Driver: "codex"},
		"a secret setting":    {Driver: "claudeAgent", Environment: []envVar{{Name: "ANTHROPIC_API_KEY", ValueRedacted: true}}},
		"settings of its own": {Driver: "claudeAgent", Config: map[string]any{"launchArgs": "--settings ~/mine.json"}},
	} {
		_, err := ruledInstance(map[string]providerInstance{"x": own}, "x", testHook, harness.RunMCP{})
		require.ErrorIs(t, err, apperrs.ErrConflict, name)
	}
	_, err := ruledInstance(nil, "claudeAgent", harness.Hook{Command: `"/home/alice/it's/runner"`, Shell: "bash"}, harness.RunMCP{})
	require.ErrorIs(t, err, apperrs.ErrConflict)
	_, err = guestInstance(nil, "codex", "https://nexul.example.com/mcp", "t", "x", testHook)
	require.ErrorIs(t, err, apperrs.ErrConflict, "nor does a run on an instance of its own go unheld")
}

func TestRuledInstance_IsTheProviderWithAHookNoSettingsFileCanSwitchOff(t *testing.T) {
	own := map[string]providerInstance{"work": {Driver: "claudeAgent", DisplayName: "Work", Environment: []envVar{{Name: "HTTPS_PROXY", Value: "http://proxy:3128"}},
		Config: map[string]any{"homePath": "/home/alice/.claude-work", "launchArgs": "--add-dir /srv"}}}

	inst, err := ruledInstance(own, "work", testHook, harness.RunMCP{})
	require.NoError(t, err)

	assert.Equal(t, "Work (Nexul rules)", inst.DisplayName)
	assert.Equal(t, "/home/alice/.claude-work", inst.Config["homePath"], "the same home, so the same sessions and sign-in")
	assert.Equal(t, envVar{Name: "HTTPS_PROXY", Value: "http://proxy:3128"}, inst.Environment[0])
	args, ok := inst.Config["launchArgs"].(string)
	require.True(t, ok)
	raw, ok := strings.CutPrefix(args, "--add-dir /srv --settings '")
	require.True(t, ok, args)
	var settings struct {
		DisableAllHooks *bool `json:"disableAllHooks"`
		Hooks           map[string][]struct {
			Matcher *string `json:"matcher"`
			Hooks   []struct{ Type, Command, Shell, OnFailure string }
		} `json:"hooks"`
	}
	require.NoError(t, json.Unmarshal([]byte(strings.TrimSuffix(raw, "'")), &settings))
	require.NotNil(t, settings.DisableAllHooks)
	assert.False(t, *settings.DisableAllHooks)
	require.Len(t, settings.Hooks["PreToolUse"], 1)
	assert.Nil(t, settings.Hooks["PreToolUse"][0].Matcher, "every tool")
	asks := settings.Hooks["PreToolUse"][0].Hooks[0]
	assert.Equal(t, testHook, harness.Hook{Command: asks.Command, Shell: asks.Shell})
	assert.Equal(t, "block", asks.OnFailure, "one that hangs stops the call as well")
	assert.Equal(t, "--add-dir /srv", own["work"].Config["launchArgs"], "the person's own provider is left as it is")
}

func TestOpenRuled_MakesItOnceAndFollowsTheProviderOnlyWhileIdle(t *testing.T) {
	f, h := newFake(t, protocol)
	f.SessionPermissions = []string{"orchestration:operate", "providers:manage"}
	s := f.Session()

	id, err := h.OpenRuled(t.Context(), s, "claudeAgent", testHook, harness.RunMCP{}, true)
	require.NoError(t, err)
	again, err := h.OpenRuled(t.Context(), s, "claudeAgent", testHook, harness.RunMCP{}, true)
	require.NoError(t, err)
	assert.Equal(t, id, again)
	require.Len(t, f.SettingsUpdates, 1, "a later run finds it there")
	providers, err := h.ListProviders(t.Context(), s)
	require.NoError(t, err)
	assert.False(t, slicesHasID(providers, id), "nobody picks it for a run in Nexul")

	moved := harness.Hook{Command: strings.Replace(testHook.Command, "/home/alice", "/opt", 1), Shell: "bash"}
	_, err = h.OpenRuled(t.Context(), s, "claudeAgent", moved, harness.RunMCP{}, false)
	require.NoError(t, err)
	require.Len(t, f.SettingsUpdates, 1, "a run on it isn't cut off")
	_, err = h.OpenRuled(t.Context(), s, "claudeAgent", moved, harness.RunMCP{}, true)
	require.NoError(t, err)
	require.Len(t, f.SettingsUpdates, 2)

	f.Instances[id]["config"].(map[string]any)["launchArgs"] = "" //nolint:forcetypeassert // the fake keeps what it was sent
	_, err = h.OpenRuled(t.Context(), s, "claudeAgent", moved, harness.RunMCP{}, true)
	require.NoError(t, err)
	assert.Len(t, f.SettingsUpdates, 3, "a hook taken out in T3 Code is put back")
}

func TestOpenRuled_ASessionWithoutProvidersManageIsToldToPairAgain(t *testing.T) {
	f, h := newFake(t, protocol)
	f.SessionPermissions = []string{"orchestration:operate"}

	_, err := h.OpenRuled(t.Context(), f.Session(), "claudeAgent", testHook, harness.RunMCP{}, true)

	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Contains(t, err.Error(), "pair the computer again")
}

func TestRetireRuled_TakesTheHookOutAndLeavesTheThreadsTheirProvider(t *testing.T) {
	f, h := newFake(t, protocol)
	f.SessionPermissions = []string{"orchestration:operate", "providers:manage"}
	mine, other := f.Session(), f.Session()
	mine.ComputerID, other.ComputerID = "c-1", "c-2"
	id, err := h.OpenRuled(t.Context(), mine, "claudeAgent", testHook, harness.RunMCP{}, true)
	require.NoError(t, err)
	theirs, err := h.OpenRuled(t.Context(), other, "claudeAgent", testHook, harness.RunMCP{}, true)
	require.NoError(t, err)
	require.NotEqual(t, id, theirs, "two Nexul instances on one T3 Code have a copy each")

	require.NoError(t, h.RetireRuled(t.Context(), mine))

	require.Contains(t, f.Instances, id, "T3 Code refuses a thread whose provider is gone")
	raw, err := json.Marshal(f.Instances[id])
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "check-tool-call")
	assert.Contains(t, string(raw), "Claude (from Nexul)")
	raw, err = json.Marshal(f.Instances[theirs])
	require.NoError(t, err)
	assert.Contains(t, string(raw), "check-tool-call")
}

// TestRetireRuled_ACopyWithNoConfigIsLeftAsItIs: T3 Code drops the config when a person clears its last field, and this
// panicked, so the computer could not be removed from Nexul.
func TestRetireRuled_ACopyWithNoConfigIsLeftAsItIs(t *testing.T) {
	f, h := newFake(t, protocol)
	f.SessionPermissions = []string{"orchestration:operate", "providers:manage"}
	s := f.Session()
	s.ComputerID = "c-1"
	id, err := h.OpenRuled(t.Context(), s, "claudeAgent", testHook, harness.RunMCP{}, true)
	require.NoError(t, err)
	delete(f.Instances[id], "config")

	require.NoError(t, h.RetireRuled(t.Context(), s))

	assert.Equal(t, "Claude (from Nexul)", f.Instances[id]["displayName"])
}

var testMCP = harness.RunMCP{URL: "https://nexul.example.com/mcp", HeadersHelper: `"/home/alice/nexul/runner" mcp-headers "/t"`}

func TestRuledInstance_ARunsOwnTokenNeedsAnAgentThatAsksForIt(t *testing.T) {
	_, err := ruledInstance(map[string]providerInstance{"x": {Driver: "codex"}}, "x", harness.Hook{}, testMCP)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	_, err = ruledInstance(map[string]providerInstance{"x": {Driver: "claudeAgent", Config: map[string]any{"launchArgs": "--mcp-config=mine.json"}}}, "x", harness.Hook{}, testMCP)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Contains(t, err.Error(), "--mcp-config")
}

func TestOpenRuled_RunsWithATokenOfTheirOwnShareOneLastingCopy(t *testing.T) {
	f, h := newFake(t, protocol)
	f.SessionPermissions = []string{"orchestration:operate", "providers:manage"}
	s := f.Session()

	id, err := h.OpenRuled(t.Context(), s, "claudeAgent", harness.Hook{}, testMCP, true)
	require.NoError(t, err)
	again, err := h.OpenRuled(t.Context(), s, "claudeAgent", harness.Hook{}, testMCP, false)
	require.NoError(t, err)
	assert.Equal(t, id, again)
	both, err := h.OpenRuled(t.Context(), s, "claudeAgent", testHook, testMCP, true)
	require.NoError(t, err)
	rules, err := h.OpenRuled(t.Context(), s, "claudeAgent", testHook, harness.RunMCP{}, true)
	require.NoError(t, err)
	assert.NotEqual(t, id, both)
	assert.NotEqual(t, rules, both, "a turn with rules alone never swaps the copy under a run")

	args := f.Instances[id]["config"].(map[string]any)["launchArgs"].(string) //nolint:forcetypeassert // the fake keeps what it was sent
	raw, ok := strings.CutPrefix(args, "--mcp-config '")
	require.True(t, ok, args)
	assert.JSONEq(t, `{"mcpServers":{"nexul":{"type":"http","url":"https://nexul.example.com/mcp","headersHelper":"\"/home/alice/nexul/runner\" mcp-headers \"/t\""}}}`, strings.TrimSuffix(raw, "'"))

	require.NoError(t, h.RetireRuled(t.Context(), s))
	raw2, err := json.Marshal(f.Instances)
	require.NoError(t, err)
	assert.NotContains(t, string(raw2), "mcp-headers")
	assert.NotContains(t, string(raw2), "check-tool-call")
}

func TestOpenRuled_ARunGoesOnThePersonsOwnProviderWhenItsSettingsAskForTheToken(t *testing.T) {
	f, h := newFake(t, protocol)
	f.SessionPermissions = []string{"orchestration:operate", "providers:manage"}
	s, asked := f.Session(), testMCP
	asked.InSettings = true

	id, err := h.OpenRuled(t.Context(), s, "claudeAgent", harness.Hook{}, asked, true)
	require.NoError(t, err)
	assert.Equal(t, "claudeAgent", id)
	assert.Empty(t, f.SettingsUpdates, "T3 Code gets no second Claude")

	copied, err := h.OpenRuled(t.Context(), s, "claudeAgent", testHook, testMCP, true)
	require.NoError(t, err)
	_, err = h.OpenRuled(t.Context(), s, "claudeAgent", testHook, asked, true)
	require.NoError(t, err)
	assert.Len(t, f.SettingsUpdates, 1, "a copy made before stays as it is")
	assert.NotEqual(t, "claudeAgent", copied, "rules still need launch arguments of their own")
}

func TestReadsOwnSettings_NotWhereItsServersComeFromElsewhere(t *testing.T) {
	assert.True(t, readsOwnSettings(providerInstance{Config: map[string]any{"launchArgs": "--add-dir /srv"}}))
	for name, inst := range map[string]providerInstance{
		"another home":           {Config: map[string]any{"homePath": "/home/alice/.claude-work"}},
		"servers of its own":     {Config: map[string]any{"launchArgs": "--strict-mcp-config"}},
		"some settings only":     {Config: map[string]any{"launchArgs": "--setting-sources project"}},
		"a home from its values": {Environment: []envVar{{Name: "CLAUDE_CONFIG_DIR", Value: "/srv/claude"}}},
	} {
		assert.False(t, readsOwnSettings(inst), name)
	}
}
