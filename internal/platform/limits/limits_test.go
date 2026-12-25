package limits

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCutTextTo_ACutInsideACodeBlock_EndsTheBlockBeforeTheMark(t *testing.T) {
	const size = 120
	long := strings.Repeat("x = 1\n", 100)
	for name, tc := range map[string]struct{ body, closing string }{
		"backticks":                       {"```go\n" + long, "\n```"},
		"a longer fence around a shorter": {"````md\n```\n" + long, "\n````"},
		"tildes in a list item":           {"- a\n  ~~~\n" + long, "\n  ~~~"},
		"a block that has ended":          {"```\ncode\n```\n" + long, ""},
		"code in a line":                  {"```not a block``` " + long, ""},
	} {
		cut := CutTextTo(tc.body, size)
		assert.LessOrEqual(t, len(cut), size, name)
		text, found := strings.CutSuffix(cut, textMark)
		assert.True(t, found, "%s: the mark is last", name)
		body, closed := strings.CutSuffix(text, tc.closing)
		assert.True(t, closed && strings.HasPrefix(tc.body, body), "%s: %q", name, text)
	}
}
