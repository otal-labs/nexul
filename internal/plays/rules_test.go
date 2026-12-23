package plays

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/otal-labs/nexul/internal/agent"
)

func TestSaysChecked_ReadsTheLastWordOnIt(t *testing.T) {
	on, off, step := ActivityEntry{CallID: agent.RulesOnPrefix + "t-1"}, ActivityEntry{CallID: agent.RulesOffPrefix + "t-2:5"}, ActivityEntry{CallID: "c-1"}
	assert.False(t, saysChecked(&Trail{Activity: []ActivityEntry{step}}))
	assert.True(t, saysChecked(&Trail{Activity: []ActivityEntry{on, step}}))
	assert.False(t, saysChecked(&Trail{Activity: []ActivityEntry{on, off, step}}), "said once, not at every reopening")
	assert.True(t, saysChecked(&Trail{Activity: []ActivityEntry{on, off, on}}))
}
