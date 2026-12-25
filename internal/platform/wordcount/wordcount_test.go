package wordcount

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestChanged_CountsWordsAddedAndRemoved(t *testing.T) {
	tests := []struct {
		name           string
		before, after  string
		added, removed int
	}{
		{"identical text changes nothing", "one two three", "one two three", 0, 0},
		{"whitespace alone changes nothing", "one  two\nthree", "one two three", 0, 0},
		{"an inserted word is one added", "one three", "one two three", 1, 0},
		{"a dropped word is one removed", "one two three", "one three", 0, 1},
		{"a replaced word is one of each", "one two three", "one 2 three", 1, 1},
		{"an empty before adds every word", "", "one two", 2, 0},
		{"an empty after removes every word", "one two", "", 0, 2},
		{"two empty texts change nothing", "", "", 0, 0},
		{"a tail edit is counted past the matching start", "a b c d", "a b c e f", 2, 1},
		{"a head edit is counted before the matching end", "x b c d", "y z b c d", 2, 1},
		{"a moved word counts once each way", "a b c", "b c a", 1, 1},
		{"a repeated word is matched once per occurrence", "a a b", "a b", 0, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			added, removed := Changed(tt.before, tt.after)
			assert.Equal(t, tt.added, added, "added")
			assert.Equal(t, tt.removed, removed, "removed")
		})
	}
}

// A save counts its words inside the write, so a long text rewritten throughout held up every other write for minutes.
func TestChanged_ALongTextRewritten_TakesTimeInStepWithItsLength(t *testing.T) {
	const words = 150_000
	var before, after strings.Builder
	for i := range words {
		fmt.Fprintf(&before, "a%d kept ", i)
		fmt.Fprintf(&after, "b%d kept ", i)
	}
	start := time.Now()
	added, removed := Changed(before.String(), after.String()+"more")
	assert.Less(t, time.Since(start), 20*time.Second, "it takes a fraction of a second, and took minutes")
	assert.Equal(t, words+1, added, "added")
	assert.Equal(t, words, removed, "removed")
}
