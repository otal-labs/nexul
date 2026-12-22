package fence_test

import (
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/platform/fence"
	"github.com/otal-labs/nexul/internal/platform/fence/fencetest"
)

// TestLine_AnyText_IsOnePlainLineInsideItsCap: every title and name from outside goes through it, on its way in or shown.
func TestLine_AnyText_IsOnePlainLineInsideItsCap(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		limit := rapid.IntRange(1, 40).Draw(t, "limit")
		line := func(s string) string { return fence.Line(s, limit) }
		out := line(fencetest.Line(t, "text"))
		fencetest.OneLine(t, out, line)
		require.LessOrEqual(t, utf8.RuneCountInString(out), limit)
	})
}
