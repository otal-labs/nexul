package plays_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/plays"
)

// TestPipelineUpdate_RefusesAStepThatIsAPlayAndAGate: saved as the play alone, the pipeline would run past the person the
// gate was for, and its answer would not say so.
func TestPipelineUpdate_RefusesAStepThatIsAPlayAndAGate(t *testing.T) {
	p := newPipelineRig(t)
	update := plays.PipelineMCPTools(p.Runner)[1]
	for _, gate := range []string{`"gate":"Plan check"`, `"role_id":"r-lead"`} {
		_, err := update.Call(as(t.Context(), dev), json.RawMessage(`{"workspace_id":"`+ws+`","name":"Both","steps":[{"play_id":"`+p.plan.ID+`",`+gate+`}]}`))
		require.ErrorIs(t, err, apperrs.ErrInvalid, gate)
		require.ErrorContains(t, err, "step 1")
	}
}
