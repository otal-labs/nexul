package mcp

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
)

const unaskedArgs = "testdata/unasked_args.txt"

// TestApprovalPolicy_EveryArgumentIsAskedForOrNeedsNoAsking: a new argument of a tool an ask-first token may call fails
// here until someone maps it in the tool's rule, or lists it as one that needs no asking.
func TestApprovalPolicy_EveryArgumentIsAskedForOrNeedsNoAsking(t *testing.T) {
	raw, err := os.ReadFile(unaskedArgs)
	require.NoError(t, err)
	listed := map[string][]string{}
	for line := range strings.Lines(string(raw)) {
		tool, args, ok := strings.Cut(strings.TrimSpace(line), ":")
		if ok && !strings.HasPrefix(tool, "#") {
			listed[tool] = strings.Fields(args)
		}
	}
	askable := AskableTools(RegistryOptions{})
	for _, tool := range surface() {
		rule, ok := auth.ToolRuleOf(tool.Name)
		if !ok || !slices.Contains(askable, tool.Name) || rule.Class == auth.Always || rule.Class == auth.Refused {
			assert.NotContains(t, listed, tool.Name, "%s asks whatever is sent, or never does; drop its line from %s", tool.Name, unaskedArgs)
			continue
		}
		unasked := []string{}
		for _, path := range argPaths(tool.InputSchema, "") {
			if !asksFor(rule, tool.InputSchema, path) {
				unasked = append(unasked, path)
			}
		}
		assert.ElementsMatch(t, unasked, listed[tool.Name], "%s: an argument on the left alone is asked for by nothing: could sending it "+
			"give access, run code, deploy or expose, send outside, or destroy or hide data a ticked tool guards? Then map it in "+
			"toolRules (internal/auth/approval_policy.go), else add it to %s. One on the right alone is asked for now, or gone.", tool.Name, unaskedArgs)
		delete(listed, tool.Name)
	}
	assert.Empty(t, listed, "%s names tools that are gone", unaskedArgs)
}

// argPaths are a schema's arguments, those of an object argument as arg.field.
func argPaths(s *jsonschema.Schema, prefix string) []string {
	var out []string
	for name, p := range s.Properties {
		if prefix == "" && len(p.Properties) > 0 {
			out = append(out, argPaths(p, name+".")...)
			continue
		}
		out = append(out, prefix+name)
	}
	slices.Sort(out)
	return out
}

// asksFor tries the argument with each kind of value a rule looks for.
func asksFor(rule auth.ToolRule, s *jsonschema.Schema, path string) bool {
	head, field, nested := strings.Cut(path, ".")
	if slices.ContainsFunc(slices.Concat(rule.RefusedWith, rule.AskedWith), func(p string) bool { return p == path || p == head }) {
		return true
	}
	p := s.Properties[head]
	if nested {
		p = p.Properties[field]
	}
	for _, v := range samples(p) {
		if nested {
			v = map[string]any{field: v}
		}
		raw, _ := json.Marshal(v) //nolint:errcheck // a sample always encodes
		args := auth.CallArgs{head: raw}
		if rule.Asks != nil && rule.Asks(args) || rule.RefusedWhen != nil && rule.RefusedWhen(args) || rule.StandsFor != nil && len(rule.StandsFor(args)) > 0 {
			return true
		}
	}
	return false
}

// samples are values of p's type: both switches, a mention that starts an agent, and a template that agents run on.
func samples(p *jsonschema.Schema) []any {
	kind := p.Type
	for _, k := range p.Types {
		if k != "null" {
			kind = k
		}
	}
	switch kind {
	case "boolean":
		return []any{true, false}
	case "integer", "number":
		return []any{1}
	case "array":
		out := []any{}
		for _, v := range samples(p.Items) {
			out = append(out, []any{v})
		}
		return out
	case "object":
		if len(p.Properties) == 0 {
			return []any{map[string]any{"x": "x"}}
		}
		out := []any{}
		for name, f := range p.Properties {
			for _, v := range samples(f) {
				out = append(out, map[string]any{name: v})
			}
		}
		return out
	}
	return []any{"x", "@Agent", "agent_prompt"}
}
