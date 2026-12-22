package richtext

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Reading a body as JSON is most of what rendering it costs, so nothing on the way to markdown may read it twice.
func TestToMarkdown_AStructuredBody_IsParsedOnce(t *testing.T) {
	body, err := Normalize(strings.Repeat("A line with **bold** and a [link](https://example.com).\n\n", 200))
	require.NoError(t, err)
	parsing := testing.AllocsPerRun(5, func() { _, _ = UnmarshalJSON(body) })              //nolint:errcheck // checked below
	rendering := testing.AllocsPerRun(5, func() { _, _ = JSONToMarkdown(body) }) - parsing //nolint:errcheck // checked below

	assert.Less(t, testing.AllocsPerRun(5, func() { _, _ = ToMarkdown(body) }), rendering+1.5*parsing) //nolint:errcheck // checked below
	md, err := ToMarkdown(body)
	require.NoError(t, err)
	assert.Contains(t, md, "**bold**")
}
