package docs

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// A stranger's query is cut before it reaches SQL: at most 8 words of 2 characters or more from its first 200
// characters, so a long query of one-letter words is no search at all.
func TestSearchWords_CapTheQueryBeforeSQL(t *testing.T) {
	assert.Empty(t, searchWords(strings.Repeat("a ", 1040)))
	assert.Equal(t, []string{"ab", "cd", "ef", "gh", "ij", "kl", "mn", "op"}, searchWords("ab cd x ef gh ij kl mn op qr st"))
	assert.Empty(t, searchWords(strings.Repeat(" ", 200)+"never read"), "nothing past 200 characters")
	assert.Equal(t, []string{"stall"}, searchWords("Stall!"))
}
