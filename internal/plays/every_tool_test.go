package plays

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

// Each thing that holds a run to less sends it to an instance made for it alone, not to one whose token may do everything.
func TestMayDoAll_OnlyARunHeldToNothing(t *testing.T) {
	t.Parallel()
	assert.True(t, mayDoAll(mcptool.ToolsetFull, nil, nil))
	assert.False(t, mayDoAll("tickets_docs", nil, nil), "a toolset")
	assert.False(t, mayDoAll(mcptool.ToolsetFull, []string{"stack_deploy"}, nil), "a tool it asks before")
	assert.False(t, mayDoAll(mcptool.ToolsetFull, nil, []string{"server-1"}), "outside servers")
}
