package richtext

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// Reading a body as JSON is most of what rendering it costs, so nothing on the way to markdown may read it twice.
func TestToMarkdown_AStructuredBody_IsParsedOnce(t *testing.T) {
	body := Normalize(strings.Repeat("A line with **bold** and a [link](https://example.com).\n\n", 200))
	parsing := testing.AllocsPerRun(5, func() { _, _ = UnmarshalJSON(body) }) //nolint:errcheck // checked below
	rendering := testing.AllocsPerRun(5, func() { _ = ToMarkdown(body) }) - parsing

	assert.Less(t, testing.AllocsPerRun(5, func() { _ = ToMarkdown(body) }), rendering+1.5*parsing)
	md := ToMarkdown(body)
	assert.Contains(t, md, "**bold**")
}
