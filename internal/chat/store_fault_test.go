package chat

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// blinkingRepo fails the first read of a conversation and answers everything after it, as a busy database does.
type blinkingRepo struct {
	*fakeRepo
	failed bool
}

func (r *blinkingRepo) GetConversation(ctx context.Context, id string) (*Conversation, error) {
	if !r.failed {
		r.failed = true
		return nil, errors.New("disk I/O error")
	}
	return r.fakeRepo.GetConversation(ctx, id)
}

// A conversation says who reads it, so one that could not be read is no reason to let someone in.
func TestMessages_WhenTheirConversationCannotBeRead_NothingIsReadOrWritten(t *testing.T) {
	f := newPrivateFixture(t)
	m, err := f.s.PostMessage(as("u-1"), f.secret.ID, "u-1", "the launch slips")
	require.NoError(t, err)
	_, err = f.s.React(as("u-3"), m.ID, "u-3", "👍", true)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "u-3 is not in the channel")

	for name, call := range map[string]func() error{
		"react": func() error { _, err := f.s.React(as("u-3"), m.ID, "u-3", "👍", true); return err },
		"list":  func() error { _, err := f.s.ListMessages(as("u-3"), f.secret.ID, "u-3", 50); return err },
		"read":  func() error { return f.s.MarkRead(as("u-3"), f.secret.ID, "u-3") },
	} {
		f.s.repo = &blinkingRepo{fakeRepo: f.repo}
		err := call()
		require.ErrorContains(t, err, "disk I/O error", name)
		assert.False(t, permissions.Refused(err), name)
	}
	stored, err := f.repo.GetMessage(t.Context(), m.ID)
	require.NoError(t, err)
	assert.Empty(t, stored.Reactions)
}

func TestPostLineComment_InAConversationThatIsNotThere_IsNotFound(t *testing.T) {
	_, err := newTestService(newFakeRepo()).PostLineComment(as("u-1"), "gone", "u-1", "why?", DiffLine{Repo: "acme/app", Number: 7, Commit: "abc1234", Path: "app.go", Line: 12}, AgentTurn{})
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestDocThread_WhenTheDocCheckCannotBeRead_IsAFaultNotAMissingDoc(t *testing.T) {
	s := newTestServiceWithDocAccess(newFakeRepo(), &fakeDocAccess{err: errors.New("disk I/O error")})
	_, err := s.GetOrCreateDocThread(as("u-1"), "w-1", "d-1", "u-1")
	require.ErrorContains(t, err, "disk I/O error")
	assert.False(t, permissions.Refused(err))
	_, err = s.listed(as("u-1"), "u-1", []*Conversation{{ID: "c-1", WorkspaceID: "w-1", Kind: KindDocThread, DocID: "d-1"}})
	require.ErrorContains(t, err, "disk I/O error", "nor a thread left out of the list")
}
