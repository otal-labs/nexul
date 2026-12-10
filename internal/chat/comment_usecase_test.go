package chat

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func TestDocComments(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	s := newTestServiceWithDocAccess(repo, newFakeDocAccess("owner:doc-1"))
	thread, err := s.GetOrCreateDocThread(ctx, "w-1", "doc-1", "owner")
	require.NoError(t, err)
	channel, err := s.CreateChannel(ctx, "w-1", "owner", "general")
	require.NoError(t, err)
	plain, err := s.PostMessage(ctx, thread.ID, "owner", "hello")
	require.NoError(t, err)
	comment := func(in Comment) (*Message, error) {
		in.AuthorID = "owner"
		if in.ConversationID == "" {
			in.ConversationID = thread.ID
		}
		return s.PostComment(ctx, in)
	}

	root, err := comment(Comment{Body: "fix this @Agent", Anchor: " the sentence "})
	require.NoError(t, err)
	assert.Equal(t, "the sentence", root.Anchor)
	assert.Empty(t, root.Mentions, "a comment starts no agent turn")

	refusals := []struct {
		name string
		in   Comment
		want error
	}{
		{"neither anchor nor reply", Comment{Body: "x"}, apperrs.ErrInvalid},
		{"both anchor and reply", Comment{Body: "x", Anchor: "a", ReplyTo: root.ID}, apperrs.ErrInvalid},
		{"an anchor over the cap", Comment{Body: "x", Anchor: string(make([]rune, maxAnchorRunes+1))}, apperrs.ErrInvalid},
		{"outside a doc thread", Comment{ConversationID: channel.ID, Body: "x", Anchor: "a"}, apperrs.ErrInvalid},
		{"a reply to a plain message", Comment{Body: "x", ReplyTo: plain.ID}, apperrs.ErrNotFound},
	}
	for _, r := range refusals {
		_, err := comment(r.in)
		assert.ErrorIs(t, err, r.want, r.name)
	}
	_, err = s.PostComment(ctx, Comment{ConversationID: thread.ID, AuthorID: "stranger", Body: "x", Anchor: "a"})
	assert.ErrorIs(t, err, apperrs.ErrForbidden, "commenting takes the doc thread's access")
	_, err = s.ResolveComment(ctx, root.ID, "stranger", true)
	assert.ErrorIs(t, err, apperrs.ErrForbidden, "resolving takes the doc thread's access")
	_, err = s.ResolveComment(ctx, plain.ID, "owner", true)
	assert.ErrorIs(t, err, apperrs.ErrNotFound, "a plain message is no comment")

	_, err = comment(Comment{Body: "on it", ReplyTo: root.ID})
	require.NoError(t, err)
	resolved, err := s.ResolveComment(ctx, root.ID, "owner", true)
	require.NoError(t, err)
	require.NotNil(t, resolved.ResolvedAt)
	assert.Equal(t, "owner", resolved.ResolvedBy)
	_, err = comment(Comment{Body: "late", ReplyTo: root.ID})
	assert.ErrorIs(t, err, apperrs.ErrInvalid, "a resolved comment takes no reply until reopened")

	reopened, err := s.ResolveComment(ctx, root.ID, "owner", false)
	require.NoError(t, err)
	assert.Nil(t, reopened.ResolvedAt)
	_, err = comment(Comment{Body: "again", ReplyTo: root.ID})
	assert.NoError(t, err)
}
