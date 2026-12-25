package richtext

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A body is rendered inside the write that saves it, so one that took the square of its length held up every other write.
func TestMarkdown_ManyOpenTags_TakeTimeInStepWithTheirNumber(t *testing.T) {
	t.Parallel()
	start := time.Now()
	body, err := json.Marshal(Node{Type: "doc", Content: []Node{{Type: "paragraph", Content: []Node{{Type: "text", Text: strings.Repeat("<a ", 100_000)}}}}})
	require.NoError(t, err)
	_, err = ToMarkdown(string(body))
	require.NoError(t, err)
	_, err = Normalize(strings.Repeat("<u>x ", 20_000))
	require.NoError(t, err)
	assert.Less(t, time.Since(start), 20*time.Second, "it takes a fraction of a second, and took minutes")
}
