package plays

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

type fakeReleaseNotes struct {
	src NotesSource
	err error
}

func (f fakeReleaseNotes) NotesSource(context.Context, string) (NotesSource, error) {
	return f.src, f.err
}

func notesRun(f *runnerFixture) RunInput {
	f.plays.byID["play-notes"] = &Play{ID: "play-notes", WorkspaceID: workspaceID, Label: draftNotesLabel, Type: TypeDoc, Enabled: true,
		Instructions: draftNotesInstructions, BuiltinKey: DraftNotesKey, Toolset: mcptool.ToolsetTicketsDocs}
	return RunInput{PlayID: "play-notes", TargetType: TargetDoc, TargetID: docID, Via: ViaWeb}
}

// TestRun_ANotesRunIsHeldToTheProjectsEveryReaderOpens: its token reads no other project, it is handed the tickets it may
// write about between markers, and its doc stays unlocked for it to write.
func TestRun_ANotesRunIsHeldToTheProjectsEveryReaderOpens(t *testing.T) {
	f := newRunnerFixture()
	f.runner.releases = fakeReleaseNotes{src: NotesSource{Listing: "Release: 2.4\n\n- [Login times out](/tickets/t-1)", ProjectIDs: []string{projectID, "proj-2"}}}

	trail, err := f.runner.Run(eventbus.WithHeldTo(ctxAs(starter), []string{"doc_delete"}), notesRun(f))
	require.NoError(t, err)
	<-f.turns.done

	assert.ElementsMatch(t, []string{"doc_delete", eventbus.HeldProject + projectID, eventbus.HeldProject + "proj-2"}, trail.HeldTo,
		"on the trail, so an answer or a continued run is held the same way")
	inside, _, ok := FencedBody(strings.Join(f.turns.last().Play.Blocks, "\n"), "RELEASE")
	require.True(t, ok)
	assert.Contains(t, inside, "Login times out")
	locked, _ := f.locks.state(docID)
	assert.False(t, locked)
}

func TestRun_ANotesRunOnADocOfNoRelease_IsRefusedAndStartsNothing(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
		says string
	}{
		{"no release", apperrs.ErrNotFound, "press it on the release's page"},
		{"nothing every reader opens", apperrs.ErrConflict, "conflict"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newRunnerFixture()
			f.runner.releases = fakeReleaseNotes{err: tt.err}
			_, err := f.runner.Run(ctxAs(starter), notesRun(f))
			require.ErrorContains(t, err, tt.says)
			assert.Empty(t, f.trails.all(), "no trail, no turn")
		})
	}
}

func TestSeedDefaults_TheNotesPlayShipsOffAndNarrowed(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, newFakePerm(nil))
	require.NoError(t, s.SeedDefaults(context.Background(), workspaceID))
	p, err := s.builtin(context.Background(), workspaceID, DraftNotesKey)
	require.NoError(t, err)
	assert.Equal(t, []any{false, mcptool.ToolsetTicketsDocs}, []any{p.Enabled, p.Toolset})
	for _, a := range repo.autoPlays {
		assert.NotEqual(t, p.ID, a.PlayID, "nothing starts it but a press")
	}
}
