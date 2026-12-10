package mcp

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/otal-labs/nexul/internal/auth"
)

// TestApprovalPolicy_ClassifiesEveryToolThatChangesSomething keeps the gate's table complete: a new tool fails here until
// someone decides what a token that asks before anything does with it, and a removed tool leaves no stale row.
func TestApprovalPolicy_ClassifiesEveryToolThatChangesSomething(t *testing.T) {
	askable := AskableTools(RegistryOptions{})
	for _, tool := range surface() {
		if !slices.Contains(askable, tool.Name) {
			continue
		}
		rule, ok := auth.ToolRuleOf(tool.Name)
		if !assert.True(t, ok, "%s is not classified: add it to toolRules in internal/auth/approval_policy.go as plain, always asked, "+
			"refused when gated, or with argument mappings, by whether a call could give access, run code, deploy or expose, send "+
			"outside, or destroy or hide data a ticked tool guards", tool.Name) {
			continue
		}
		if rule.Class != auth.Plain {
			assert.NotEmpty(t, rule.Why, "%s is %s: say why in its row", tool.Name, rule.Class)
		}
		if tool.Hints.MintsCredential {
			assert.Equal(t, auth.Refused, rule.Class, "%s mints a credential, so a gated token is refused it", tool.Name)
		}
		mapped := len(rule.RefusedWith) > 0 || len(rule.AskedWith) > 0 || rule.Asks != nil || rule.RefusedWhen != nil || rule.StandsFor != nil
		assert.Equal(t, rule.Class == auth.Mapped, mapped, "%s: argument mappings and the class %q disagree", tool.Name, rule.Class)
	}
	for _, name := range auth.ClassifiedTools() {
		assert.Contains(t, askable, name, "%s is classified but no longer a tool that changes something; drop its row", name)
	}
}
