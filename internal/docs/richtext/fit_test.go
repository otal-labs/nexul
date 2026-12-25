package richtext

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/mirrortest"
)

func TestFit_ABodyWhoseStoredFormIsTooLongIsCutUntilItIsNot(t *testing.T) {
	list := strings.Repeat("- [x] ok\n", 100_000)
	require.Less(t, len(list), limits.TextBytes)
	fitted, cut := Fit(list)
	assert.True(t, cut)
	assert.True(t, strings.HasPrefix(fitted, "- [x] ok\n") && strings.HasSuffix(fitted, "at most 2 MB)"), "its start is kept and the cut is marked")
	assert.LessOrEqual(t, Size(fitted), limits.TextBytes)
	assert.Greater(t, Size(fitted), limits.TextBytes*3/4, "no more is cut than has to be")

	same, cut := Fit("- [x] ok\n")
	assert.False(t, cut)
	assert.Equal(t, "- [x] ok\n", same)
}

// What the server counts is what the browser would save, so a body accepted from outside can be edited there.
func TestSize_IsWhatTheEditorSaves(t *testing.T) {
	for _, tc := range mirrortest.Load(t).EditorSizes {
		assert.Equal(t, tc.Size, Size(tc.Body), "%s as markdown", tc.Name)
		stored, err := Normalize(tc.Body)
		require.NoError(t, err)
		assert.Equal(t, tc.Size, Size(stored), "%s as it is stored", tc.Name)
	}
}

func TestFits_AShortBodyOfManyCellsIsStillMeasured(t *testing.T) {
	wide := "|" + strings.Repeat("a|", 100) + "\n|" + strings.Repeat("-|", 100) + "\n" + strings.Repeat("|b|\n", 100)
	require.Greater(t, Size(wide), 100*len(wide))
	assert.False(t, short(wide))
}
