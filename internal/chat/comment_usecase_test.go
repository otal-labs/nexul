package chat

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/paging"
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
	assert.ErrorIs(t, err, apperrs.ErrNotFound, "commenting takes the doc thread's access, and a doc they cannot read is not found")
	_, err = s.ResolveComment(ctx, root.ID, "stranger", true)
	assert.ErrorIs(t, err, apperrs.ErrNotFound, "resolving takes the doc thread's access")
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

func TestDocComments_ThreadWithoutDocReadShowsNoAnchor(t *testing.T) {
	ctx := context.Background()
	access := newFakeDocAccess("owner:doc-1", "reader:doc-1")
	s := newTestServiceWithDocAccess(newFakeRepo(), access)
	thread, err := s.GetOrCreateDocThread(ctx, "w-1", "doc-1", "owner")
	require.NoError(t, err)
	root, err := s.PostComment(ctx, Comment{ConversationID: thread.ID, AuthorID: "owner", Body: "fix", Anchor: "secret plan"})
	require.NoError(t, err)
	access.denied = map[string]bool{"reader:doc-1:docs:read": true}

	_, err = s.CommentsOfDoc(ctx, "doc-1", "reader", false)
	assert.ErrorIs(t, err, apperrs.ErrNotFound, "the doc-keyed list")
	_, _, err = s.ListDocComments(ctx, thread.ID, "reader", false, paging.Window{})
	assert.ErrorIs(t, err, apperrs.ErrNotFound, "the thread-keyed list")
	_, err = s.PostComment(ctx, Comment{ConversationID: thread.ID, AuthorID: "reader", Body: "x", ReplyTo: root.ID})
	assert.ErrorIs(t, err, apperrs.ErrNotFound, "a reply")
	_, err = s.ResolveComment(ctx, root.ID, "reader", true)
	assert.ErrorIs(t, err, apperrs.ErrNotFound, "a resolve, which answers with the anchor")

	listed, err := s.ListMessages(ctx, thread.ID, "reader", 0)
	require.NoError(t, err, "docs:thread still reads the thread")
	paged, _, err := s.PageMessages(ctx, thread.ID, "reader", paging.Window{})
	require.NoError(t, err)
	reacted, err := s.React(ctx, root.ID, "reader", "👍", true)
	require.NoError(t, err)
	for name, ms := range map[string][]*Message{"the plain list": listed, "a page": paged, "a reaction's answer": {reacted}} {
		require.NotEmpty(t, ms, name)
		assert.Empty(t, ms[0].Anchor, name)
	}
	owners, err := s.ListMessages(ctx, thread.ID, "owner", 0)
	require.NoError(t, err)
	assert.Equal(t, "secret plan", owners[0].Anchor, "hiding it from one reader leaves it for the next")
}

type fakeReviewFolders struct{ required bool }

func (f fakeReviewFolders) ReviewRequired(ctx context.Context, _ string) (bool, error) {
	actor, _ := identity.ActorFromCtx(ctx)
	return f.required && !actor.OnOwnDevice(), nil
}

func TestResolveComment_InAReviewFolderAnAgentResolvesOnlyItsOwn(t *testing.T) {
	s := newTestServiceWithDocAccess(newFakeRepo(), newFakeDocAccess("person:doc-1", "agent:doc-1"))
	s.SetReviewFolders(fakeReviewFolders{required: true})
	thread, err := s.GetOrCreateDocThread(context.Background(), "w-1", "doc-1", "person")
	require.NoError(t, err)
	persons, err := s.PostComment(context.Background(), Comment{ConversationID: thread.ID, AuthorID: "person", Body: "no", Anchor: "a"})
	require.NoError(t, err)
	agents, err := s.PostComment(context.Background(), Comment{ConversationID: thread.ID, AuthorID: "agent", Body: "done", Anchor: "b"})
	require.NoError(t, err)
	token := identity.WithActor(context.Background(), identity.Actor{ID: "agent"})
	session := identity.WithActor(context.Background(), identity.Actor{ID: "agent", Session: true})

	_, err = s.ResolveComment(token, persons.ID, "agent", true)
	assert.ErrorIs(t, err, apperrs.ErrForbidden, "a token can't hide a person's objection")
	_, err = s.ResolveComment(token, agents.ID, "agent", true)
	assert.NoError(t, err, "its own comment")
	_, err = s.ResolveComment(session, persons.ID, "agent", true)
	assert.NoError(t, err, "a person signed in as themselves")
}
