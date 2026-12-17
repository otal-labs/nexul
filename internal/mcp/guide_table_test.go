package mcp

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const mcpGuide = "../../website/src/content/docs/docs/guide/mcp-server.md"

var guideToolName = regexp.MustCompile("`([a-z][a-z0-9_]*)`")

// TestGuideTable_ListsEveryRegisteredTool keeps the user guide's tool table, the one list people read, the same as
// the registry agents get, so a tool added or renamed here fails in this package rather than in the website build.
func TestGuideTable_ListsEveryRegisteredTool(t *testing.T) {
	raw, err := os.ReadFile(mcpGuide)
	require.NoError(t, err)
	guide := string(raw)
	start := strings.Index(guide, "| Area | Tools |")
	require.GreaterOrEqual(t, start, 0, "%s lost its \"| Area | Tools |\" table", mcpGuide)
	table, _, _ := strings.Cut(guide[start:], "\n\n")

	var documented, registered []string
	for _, m := range guideToolName.FindAllStringSubmatch(table, -1) {
		documented = append(documented, m[1])
	}
	for _, tool := range surface() {
		registered = append(registered, tool.Name)
	}
	slices.Sort(documented)
	slices.Sort(registered)
	assert.Equal(t, slices.Compact(registered), slices.Compact(documented),
		"the tool table in website/src/content/docs/docs/guide/mcp-server.md must name every registered tool and no other: add a new tool's name to its area's row, rename or remove it there with the tool")
}
