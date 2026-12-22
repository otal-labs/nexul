package deploy

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestTerminalMask_HidesEachLineOfAValueOfSeveral: output is cut at a line, and a command's comes line by line, so the rest
// of a key must not stay readable when its first line is missing.
func TestTerminalMask_HidesEachLineOfAValueOfSeveral(t *testing.T) {
	mask := terminalMask(map[string]string{"KEY": "first-line\nsecond-line\r\nxy\n", "PLAIN": "single-value"})

	assert.Equal(t, "••••", mask.Replace("second-line"))
	assert.Equal(t, "a ••••\r\nb", mask.Replace("a second-line\r\nb"))
	assert.Equal(t, "••••", mask.Replace("first-line\r\nsecond-line\r\nxy\r\n"))
	assert.Equal(t, "••••", mask.Replace("single-value"))
	assert.Equal(t, "xy", mask.Replace("xy"), "too short to tell from any other text")
}
