package mcp

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/otal-labs/nexul/internal/auth"
)

// TestProjectScope_ClassifiesEveryTool keeps the scope's table complete: a new tool fails here until someone decides
// whether a token held to projects may call it, a minting tool can never be served one, and a removed tool leaves no row.
func TestProjectScope_ClassifiesEveryTool(t *testing.T) {
	names := map[string]bool{}
	for _, tool := range surface() {
		names[tool.Name] = true
		served, ok := inProject[tool.Name]
		if !assert.True(t, ok, "%s is not classified for a token held to projects: add it to inProject in internal/mcp/scope.go, "+
			"true only if everything it reaches sits in a project that the access layer checks", tool.Name) {
			continue
		}
		if tool.Hints.MintsCredential {
			assert.False(t, served, "%s mints a credential, which would carry no scope", tool.Name)
		}
	}
	for name := range inProject {
		assert.True(t, names[name], "%s is classified but no longer a tool; drop its row", name)
	}
}

// TestProjectScope_NoServedToolStartsAnAgent: a served tool that can start an agent, by toolRules' own reckoning (always
// asked, or standing for play_run with every argument carrying an @Agent mention), must be one whose mention chat
// refuses a token held to projects; otherwise the turn runs on a computer's own unscoped token.
func TestProjectScope_NoServedToolStartsAnAgent(t *testing.T) {
	for _, tool := range surface() {
		rule, ok := auth.ToolRuleOf(tool.Name)
		if !inProject[tool.Name] || !ok {
			continue
		}
		assert.NotEqual(t, auth.Always, rule.Class, "%s is always asked, so it runs code or starts agents: a token held to projects may not be served it", tool.Name)
		if rule.StandsFor == nil {
			continue
		}
		args := auth.CallArgs{}
		for name := range tool.InputSchema.Properties {
			args[name] = json.RawMessage(`"@Agent"`)
		}
		if slices.Contains(rule.StandsFor(args), "play_run") {
			assert.True(t, startsNoAgent[tool.Name], "%s can start an agent with an @Agent mention: refuse that mention for a token held to "+
				"projects below the tool and list it in startsNoAgent, or stop serving it in inProject", tool.Name)
		}
	}
}
