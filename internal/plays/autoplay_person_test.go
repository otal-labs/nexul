package plays

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func personFixture(t *testing.T) (*Service, *fakeRepo, map[Type]*Play) {
	t.Helper()
	s, repo, ps := autoPlayFixture(t)
	stack, err := s.Create(ctxAs("owner"), workspaceID, CreateInput{Label: "Investigate", Type: TypeStack})
	require.NoError(t, err)
	ps[TypeStack] = stack
	return s, repo, ps
}

func TestAutoPlayPerson_ANewOneRunsAsItsCreator(t *testing.T) {
	s, _, ps := personFixture(t)
	a, err := s.CreateAutoPlay(ctxAs("editor"), workspaceID, ps[TypeStack].ID, AutoPlayInput{Moment: MomentStackServiceCrashed})
	require.NoError(t, err)
	assert.Equal(t, []any{false, RunOnPerson, "editor", []string{}, ""}, []any{a.Enabled, a.RunOn, a.RunAs, a.ComputerIDs, a.ComputerID},
		"a stack auto play runs as whoever saved it, and names no computer")

	ticket, err := s.CreateAutoPlay(ctxAs("editor"), workspaceID, ps[TypeTicket].ID, AutoPlayInput{Moment: MomentTicketCreated, RunOn: RunOnPerson})
	require.NoError(t, err)
	assert.Equal(t, []any{RunOnPerson, "editor"}, []any{ticket.RunOn, ticket.RunAs}, "a ticket play may run as a person too")
}

func TestAutoPlayPerson_AnyOtherRunOnForgetsThePerson(t *testing.T) {
	s, _, ps := personFixture(t)
	a, err := s.CreateAutoPlay(ctxAs("editor"), workspaceID, ps[TypeTicket].ID, AutoPlayInput{Moment: MomentTicketCreated, RunOn: RunOnPerson})
	require.NoError(t, err)

	back, err := s.UpdateAutoPlay(ctxAs("editor"), workspaceID, ps[TypeTicket].ID, a.ID, false, AutoPlayInput{Moment: MomentTicketCreated, RunOn: RunOnDeveloper, RunAsMe: true})
	require.NoError(t, err)
	assert.Equal(t, []any{RunOnDeveloper, ""}, []any{back.RunOn, back.RunAs})
}
