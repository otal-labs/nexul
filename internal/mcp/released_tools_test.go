package mcp

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// releasedTool is one tool of the newest release's tools/list: every argument path ("edits[].find") with its JSON type,
// and the arguments it required.
type releasedTool struct {
	Arguments map[string]string `json:"arguments"`
	Required  []string          `json:"required"`
}

// releasedRule is what every failure below says: agents in the field keep the released tool list in their prompts.
const releasedRule = "an agent with the released tool list cached calls it: tools only grow, so add the new one beside it; " +
	"to retire it on purpose, delete it from internal/mcp/testdata/released_tools.json in the same pull request and name the ADR that decides it"

// TestReleasedTools_EveryToolAndArgumentStillTaken fails when a released tool, or an argument it took, is gone or
// changed type, or when an argument it did not require becomes required.
func TestReleasedTools_EveryToolAndArgumentStillTaken(t *testing.T) {
	raw, err := os.ReadFile("testdata/released_tools.json")
	require.NoError(t, err)
	var released map[string]releasedTool
	require.NoError(t, json.Unmarshal(raw, &released))
	require.NotEmpty(t, released)

	current := map[string]map[string]any{}
	for _, tool := range surface() {
		b, err := json.Marshal(sdkTool(tool).InputSchema)
		require.NoError(t, err)
		var schema map[string]any
		require.NoError(t, json.Unmarshal(b, &schema))
		current[tool.Name] = schema
	}
	for name, was := range released {
		schema, ok := current[name]
		if !assert.True(t, ok, "tool %s is gone; %s", name, releasedRule) {
			continue
		}
		args := map[string]string{}
		argumentPaths(schema, "", args)
		for path, typ := range was.Arguments {
			now, ok := args[path]
			if assert.True(t, ok, "%s argument %s is gone; %s", name, path, releasedRule) && typ != "" {
				assert.Equal(t, typ, now, "%s argument %s changed type; %s", name, path, releasedRule)
			}
		}
		for _, req := range stringsOf(schema["required"]) {
			assert.True(t, slices.Contains(was.Required, req), "%s now requires %s; %s", name, req, releasedRule)
		}
	}
}

// argumentPaths records every property under schema as its path and type, the way testdata/released_tools.json spells them.
func argumentPaths(schema map[string]any, prefix string, out map[string]string) {
	props, _ := schema["properties"].(map[string]any)
	for name, p := range props {
		prop, _ := p.(map[string]any)
		path := prefix + name
		out[path] = typeOf(prop)
		argumentPaths(prop, path+".", out)
		if items, ok := prop["items"].(map[string]any); ok {
			if t, ok := items["type"].(string); ok {
				out[path+"[]"] = t
			} else {
				out[path+"[]"] = ""
			}
			argumentPaths(items, path+"[].", out)
		}
	}
}

func typeOf(prop map[string]any) string {
	switch t := prop["type"].(type) {
	case string:
		return t
	case []any:
		names := stringsOf(t)
		slices.Sort(names)
		return strings.Join(names, "|")
	}
	return ""
}

func stringsOf(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, item := range list {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
