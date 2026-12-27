package plays

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func reviewModel() *ModelPick {
	return &ModelPick{Provider: "claudeAgent", Model: "claude-opus-5-6", Options: []harness.OptionSetting{{ID: "effort", Value: "medium"}}}
}

func TestCreate_Model_HalfAPickIsRefused(t *testing.T) {
	tests := []struct {
		name    string
		model   ModelPick
		wantMsg string
	}{
		{"a model without its provider", ModelPick{Model: "claude-opus-5-6"}, "needs both its provider and its model"},
		{"a provider without a model", ModelPick{Provider: "claudeAgent"}, "needs both its provider and its model"},
		{"options alone", ModelPick{Options: reviewModel().Options}, "needs both its provider and its model"},
		{"an option that is neither a choice nor a switch", ModelPick{Provider: "claudeAgent", Model: "claude-opus-5-6",
			Options: []harness.OptionSetting{{ID: "effort", Value: 3.0}}}, "model option effort must be a choice id or true/false"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTestService(newFakeRepo(), allowAll("owner"))
			_, err := s.Create(ctxAs("owner"), workspaceID, CreateInput{Label: "Review", Type: TypeDoc, Model: &tt.model})
			require.ErrorIs(t, err, apperrs.ErrInvalid)
			assert.Contains(t, err.Error(), tt.wantMsg)
		})
	}
}

func TestPlayTools_Model_SetKeptReplacedWholeAndCleared(t *testing.T) {
	_, tools, p := playToolsFixture(t)
	call := func(tool, args string) playResult {
		t.Helper()
		out, err := callTool(t, tools, ctxAs("owner"), tool, args)
		require.NoError(t, err)
		return out.(playResult)
	}
	id := `{"workspace_id":"$WS","id":"` + p.ID + `"`

	made := call("play_create", `{"workspace_id":"$WS","label":"Review","type":"doc","model":{"provider":" claudeAgent ","model":"claude-opus-5-6","options":[{"id":"effort","value":"medium"}]}}`)
	assert.Equal(t, reviewModel(), made.Model)

	call("play_update", id+`,"model":{"provider":"claudeAgent","model":"claude-opus-5-6","options":[{"id":"effort","value":"medium"}]}}`)
	assert.Equal(t, reviewModel(), call("play_update", id+`,"description":"Reviews it."}`).Model, "an update without it keeps it")
	assert.Equal(t, reviewModel(), call("play_list", id+`}`).Model)
	assert.Equal(t, &ModelPick{Provider: "claudeAgent", Model: "claude-haiku-5-5"}, call("play_update", id+`,"model":{"provider":"claudeAgent","model":"claude-haiku-5-5"}}`).Model,
		"another model never keeps the last one's effort")
	assert.Nil(t, call("play_update", id+`,"model":{}}`).Model)
}

func TestRevision_AChangedModelIsAChange(t *testing.T) {
	rev := revision(ctxAs("owner"), &Play{}, &Play{Model: reviewModel()}, 0)
	require.Len(t, rev.Changes, 1)
	assert.Equal(t, []string{"model", "", "claudeAgent claude-opus-5-6, effort medium"}, []string{rev.Changes[0].Field, rev.Changes[0].From, rev.Changes[0].To})
	assert.Empty(t, revision(ctxAs("owner"), &Play{Model: reviewModel()}, &Play{Model: reviewModel()}, 0).Changes)
}

func TestRun_Model_ThePressWinsOverThePlays(t *testing.T) {
	press := HarnessChoice{Provider: "codex", Model: "gpt-5", ModelOptions: []harness.OptionSetting{{ID: "reasoningEffort", Value: "low"}}}
	tests := []struct {
		name string
		in   HarnessChoice
		want HarnessChoice
	}{
		{"a press naming none takes the play's", HarnessChoice{}, HarnessChoice{Provider: "claudeAgent", Model: "claude-opus-5-6", ModelOptions: reviewModel().Options}},
		{"a press naming a model keeps its own, options and all", press, press},
		{"a press naming only a provider never gets another's model", HarnessChoice{Provider: "codex"}, HarnessChoice{Provider: "codex"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newRunnerFixture()
			f.plays.byID[fixPlayID].Model = reviewModel()
			in := ticketRun()
			in.Provider, in.Model, in.ModelOptions = tt.in.Provider, tt.in.Model, tt.in.ModelOptions

			_, err := f.runner.Run(ctxAs(starter), in)
			require.NoError(t, err)
			<-f.turns.done
			got := f.harness.lastChoice
			assert.Equal(t, tt.want, HarnessChoice{Provider: got.Provider, Model: got.Model, ModelOptions: got.ModelOptions})
		})
	}
}

func TestContinue_ThreadGone_ARunThatHadNoModelDoesNotTakeOneThePlayWasGivenSince(t *testing.T) {
	f := newRunnerFixture()
	in := ticketRun()
	in.ComputerID, in.HarnessProjectID = "c-1", "t3-nexul"
	trail, obs := driveTurn(t, f, in)
	obs.OnStarted("th-1")
	obs.OnFinished(harness.TurnResult{State: harness.TurnError, LastError: "Lost the connection to T3 Code"}, "")
	f.plays.byID[fixPlayID].Model = reviewModel()

	done, req := continueAsync(t, f, trail.ID, "Go on.")
	req.Observer.OnFinished(harness.TurnResult{State: harness.TurnError, LastError: "the harness session is gone", SessionGone: true}, "")
	require.NoError(t, (<-done).err)
	assert.True(t, f.harness.recorded)
	assert.Equal(t, trail.Model, f.harness.lastChoice.Model)
}
