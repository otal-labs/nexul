package testutil

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// AssertOwnDirection fails when text, which somebody typed, shows count times in a page's body other than in an element
// that takes its direction from its own words, so Arabic never reads with its full stop and brackets misplaced.
func AssertOwnDirection(t *testing.T, page, text string, count int) {
	t.Helper()
	_, body, _ := strings.Cut(page, "<body>")
	page = strings.ReplaceAll(body, "<strong>", "")
	assert.Equal(t, count, strings.Count(page, ">"+text), "places it shows")
	assert.Equal(t, count, strings.Count(page, `dir="auto">`+text)+strings.Count(page, "<bdi>"+text), "places with a direction of its own")
}
