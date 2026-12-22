package t3rpc

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
)

// The fixture is trimmed from real T3 provider snapshots (Claude and OpenCode instances).
func TestConn_Providers_ParsesConfig(t *testing.T) {
	t.Parallel()
	c := &Conn{config: json.RawMessage(`{"providers":[
		{"instanceId":"claudeAgent","driver":"claudeAgent","displayName":"Claude","enabled":true,"installed":true,"version":null,"auth":{"status":"authenticated","email":"alice@example.com"},
		 "models":[
			{"slug":"claude-opus-5-5","name":"Claude Opus 5.5","badge":"new","isCustom":false,"capabilities":{"optionDescriptors":[
				{"id":"effort","label":"Reasoning","type":"select","options":[
					{"id":"low","label":"Low"},{"id":"medium","label":"Medium","isDefault":true},
					{"id":"ultracode","label":"Ultracode","description":"xhigh effort plus multi-agent workflow orchestration"},
					{"id":"ultrathink","label":"Ultrathink"}],"promptInjectedValues":["ultrathink"]},
				{"id":"fastMode","label":"Fast Mode","type":"boolean"},
				{"id":"contextWindow","label":"Context Window","type":"select","options":[
					{"id":"200k","label":"200k"},{"id":"1m","label":"1M","isDefault":true}]}]}},
			{"slug":"claude-fable-5","name":"Claude Fable 5","isCustom":false,"isLegacy":true,"capabilities":null}
		 ]},
		{"instanceId":"opencode","driver":"opencode","enabled":true,"installed":true,"version":"2.0.22","auth":{"status":"unauthenticated"},
		 "models":[{"slug":"github-copilot/claude-haiku-4.5","name":"Claude Haiku 4.5 (latest)","subProvider":"GitHub Copilot","isCustom":false,
			"capabilities":{"optionDescriptors":[{"id":"agent","label":"Agent","type":"select","options":[
				{"id":"build","label":"Build"},{"id":"plan","label":"Plan"}],"currentValue":"build"}]}}]},
		{"instanceId":"cursor","driver":"cursor","enabled":true,"installed":true,"availability":"unavailable","models":[]},
		{"instanceId":"codex","driver":"codex","enabled":false,"installed":true,"models":[]}
	]}`)}

	providers, err := c.Providers()
	require.NoError(t, err)
	require.Len(t, providers, 2, "unavailable and disabled instances are dropped")
	assert.Equal(t, "claudeAgent", providers[0].Driver, "the driver kind travels beside the instance id for the setup gate")
	assert.Empty(t, providers[0].Version, "a null version is unknown")
	assert.Equal(t, "2.0.22", providers[1].Version, "setup gates Pi on this")
	assert.Equal(t, harness.SignedIn, providers[0].SignIn)
	assert.Equal(t, harness.SignedOut, providers[1].SignIn)
	assert.Equal(t, []harness.ProviderModel{
		{Slug: "claude-opus-5-5", Name: "Claude Opus 5.5", IsNew: true, Options: []harness.ModelOption{
			{ID: "effort", Label: "Reasoning", Type: harness.OptionSelect, Choices: []harness.OptionChoice{
				{ID: "low", Label: "Low"}, {ID: "medium", Label: "Medium", IsDefault: true},
				{ID: "ultracode", Label: "Ultracode", Description: "xhigh effort plus multi-agent workflow orchestration"},
			}},
			{ID: "fastMode", Label: "Fast Mode", Type: harness.OptionSwitch},
			{ID: "contextWindow", Label: "Context Window", Type: harness.OptionSelect, Choices: []harness.OptionChoice{
				{ID: "200k", Label: "200k"}, {ID: "1m", Label: "1M", IsDefault: true},
			}},
		}},
		{Slug: "claude-fable-5", Name: "Claude Fable 5", IsLegacy: true},
	}, providers[0].Models, "prompt-injected choices are dropped; legacy models stay, flagged")
	assert.Equal(t, []harness.ProviderModel{
		{Slug: "github-copilot/claude-haiku-4.5", Name: "Claude Haiku 4.5 (latest)", SubProvider: "GitHub Copilot", Options: []harness.ModelOption{
			{ID: "agent", Label: "Agent", Type: harness.OptionSelect, Choices: []harness.OptionChoice{
				{ID: "build", Label: "Build", IsDefault: true}, {ID: "plan", Label: "Plan"},
			}},
		}},
	}, providers[1].Models, "with no marked default, the current value is the default")
}

func TestConn_Providers_DriverNameFallback(t *testing.T) {
	t.Parallel()
	c := &Conn{config: json.RawMessage(`{"providers":[{"instanceId":"x","driver":"opencode","enabled":true,"installed":true,"models":[]}]}`)}
	providers, err := c.Providers()
	require.NoError(t, err)
	require.Len(t, providers, 1)
	assert.Equal(t, "opencode", providers[0].Name)
	assert.Equal(t, harness.SignInUnknown, providers[0].SignIn, "a provider reporting no auth is unknown")
}

// TestConn_ProviderList_EnabledWithoutItsCLIIsMissing: a provider switched on whose CLI T3 Code can't find is listed as
// missing, never usable, so placement and setup still see only the installed ones.
func TestConn_ProviderList_EnabledWithoutItsCLIIsMissing(t *testing.T) {
	t.Parallel()
	c := &Conn{config: json.RawMessage(`{"providers":[
		{"instanceId":"claudeAgent","driver":"claudeAgent","displayName":"Claude","enabled":true,"installed":true,"models":[]},
		{"instanceId":"codex","driver":"codex","displayName":"Codex","enabled":true,"installed":false,"availability":"unavailable","models":[]},
		{"instanceId":"opencode","driver":"opencode","enabled":true,"installed":false,"models":[]},
		{"instanceId":"cursor","driver":"cursor","enabled":false,"installed":false,"models":[]}
	]}`)}

	list, err := c.ProviderList()
	require.NoError(t, err)
	require.Len(t, list.Usable, 1)
	assert.Equal(t, "claudeAgent", list.Usable[0].ID)
	assert.Equal(t, []harness.Provider{
		{ID: "codex", Driver: "codex", Name: "Codex"},
		{ID: "opencode", Driver: "opencode", Name: "opencode"},
	}, list.Missing, "a disabled provider is neither")

	usable, err := c.Providers()
	require.NoError(t, err)
	assert.Equal(t, list.Usable, usable)
}

func TestConn_ProviderList_BadConfigFails(t *testing.T) {
	t.Parallel()
	c := &Conn{config: json.RawMessage(`{"providers":{}}`)}
	_, err := c.ProviderList()
	require.ErrorContains(t, err, "decode server config providers")
}

func TestConn_Providers_UsageWindowsNameTheModelsTheyAreFor(t *testing.T) {
	t.Parallel()
	c := &Conn{config: json.RawMessage(`{"providers":[
		{"instanceId":"claudeAgent","driver":"claudeAgent","enabled":true,"installed":true,"models":[],"usageLimits":{"checkedAt":"2026-12-22T09:00:00.000Z","windows":[
			{"id":"five_hour","kind":"session","label":"Session","usedPercent":41.5,"resetsAt":"2026-12-22T12:00:00.250Z","windowDurationMins":300},
			{"id":"seven_day_sonnet","kind":"weekly","label":"Weekly · Sonnet","usedPercent":100},
			{"id":"total","kind":"monthly","label":"Overall","usedPercent":7},
			{"id":"subscription","kind":"other","label":"Subscription","usedPercent":8},
			{"id":"api","kind":"monthly","label":"API","usedPercent":100},
			{"id":"go_weekly","kind":"weekly","label":"Go · Weekly","usedPercent":100},
			{"id":"gemini-quota","kind":"other","label":"Gemini · Reported quota","usedPercent":100}]}},
		{"instanceId":"opencode","driver":"opencode","enabled":true,"installed":true,"models":[],"usageLimits":{"checkedAt":"2026-12-22T09:00:00.000Z","windows":[],"unavailable":{"reason":"unsupported"}}}
	]}`)}

	providers, err := c.Providers()

	require.NoError(t, err)
	at := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	assert.Equal(t, []harness.UsageWindow{
		{ID: "five_hour", Label: "Session", UsedPercent: 41.5, ResetsAt: &at},
		{ID: "seven_day_sonnet", Label: "Weekly · Sonnet", UsedPercent: 100, Model: "Sonnet"},
		{ID: "total", Label: "Overall", UsedPercent: 7},
		{ID: "subscription", Label: "Subscription", UsedPercent: 8},
		{ID: "api", Label: "API", UsedPercent: 100, ShownOnly: true},
		{ID: "go_weekly", Label: "Go · Weekly", UsedPercent: 100, ShownOnly: true},
		{ID: "gemini-quota", Label: "Gemini · Reported quota", UsedPercent: 100, ShownOnly: true},
	}, providers[0].Usage)
	assert.Empty(t, providers[1].Usage, "an account that reports none has none")
}
