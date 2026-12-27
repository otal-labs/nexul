package plays_test

import (
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/plays"
)

var opusMedium = plays.ModelPick{Provider: "claudeAgent", Model: "claude-opus-5-6", Options: []harness.OptionSetting{{ID: "effort", Value: "medium"}}}

func (r *rig) giveModel(t *testing.T, play *plays.Play) {
	t.Helper()
	play.Model = &opusMedium
	require.NoError(t, r.store.Plays.Update(t.Context(), play, plays.Revision{}))
}

// TestPlayModel_EveryRunNobodyPressesTakesIt starts one play each way that asks for no model.
func TestPlayModel_EveryRunNobodyPressesTakesIt(t *testing.T) {
	asked := func(t *testing.T, r *rig) {
		t.Helper()
		got := r.LastChoice()
		assert.Equal(t, opusMedium, plays.ModelPick{Provider: got.Provider, Model: got.Model, Options: got.ModelOptions})
	}
	starts := map[string]func(t *testing.T, r *rig, play *plays.Play){
		"an automation's runPlay": func(t *testing.T, r *rig, play *plays.Play) {
			_, err := r.Runner.QueuePlay(asAutomation(t.Context(), dev), plays.QueuePlayInput{Play: play.Label, TicketID: "t-1"})
			require.NoError(t, err)
		},
		"an auto play": func(t *testing.T, r *rig, play *plays.Play) {
			r.autoPlay(t, play.ID, plays.MomentTicketUnblocked)
			r.unblock(t, "t-1")
		},
		"an assigned run": func(t *testing.T, r *rig, play *plays.Play) {
			_, err := r.Runner.AssignPlay(as(t.Context(), dev), play.ID, "t-1", plays.ViaWeb)
			require.NoError(t, err)
		},
	}
	for name, start := range starts {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, openStore(t))
			play := r.play(t, "Review it")
			r.giveModel(t, play)
			r.ticket("t-1")
			start(t, r, play)
			r.dispatch(t)
			require.Equal(t, plays.QueueStarted, r.only(t, "t-1").Status)
			asked(t, r)
		})
	}
	t.Run("a pipeline step", func(t *testing.T) {
		p := newPipelineRig(t)
		p.giveModel(t, p.plan)
		p.start(t)
		require.Equal(t, "Plan as "+dev, p.going(t))
		asked(t, p.rig)
	})
	t.Run("a test case", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := newCaseRig(t)
			c.giveModel(t, c.play)
			c.pressed(t, c.save(t).ID, 1)
			asked(t, c.rig)
		})
	})
}
