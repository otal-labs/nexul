package chat

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPreviewLine(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ body, want string }{
		"markdown":                    {"**Fixed** the [login](https://example.com/x) in `auth.go`", "Fixed the login in auth.go"},
		"the first block alone":       {"one\n\ntwo", "one"},
		"a line break inside":         {"one\ntwo", "one two"},
		"a list":                      {"- one\n- two", "one · two"},
		"a file alone":                {"![report \\[final\\].pdf](/api/attachments/a-1)", "report [final].pdf"},
		"a file under words":          {"see this\n\n![shot.png](/api/attachments/a-1)", "see this"},
		"a file with no name":         {"![](/api/attachments/a-1)", ""},
		"nothing":                     {"  \n", ""},
		"a question":                  {"```nexul-question\n{\"request_id\":\"r-1\",\"questions\":[{\"id\":\"q\",\"text\":\"Which **branch**?\",\"options\":[]}]}\n```", "Which branch?"},
		"a secret request":            {"```nexul-secret\n{\"id\":\"s-1\",\"label\":\"Registry token\",\"reason\":\"push\"}\n```", "Registry token"},
		"a card cut short":            {"```nexul-question\n{\"request_id\":\"r-1\",\"quest", ""},
		"at most 140 runes":           {strings.Repeat("é", 300), strings.Repeat("é", 140)},
		"at most 140 runes of a name": {"![" + strings.Repeat("é", 300) + "](/api/attachments/a-1)", strings.Repeat("é", 140)},
	} {
		assert.Equal(t, tt.want, previewLine(tt.body), name)
	}
}

func TestListConversations_PreviewsTheNewestMessageNotDeleted(t *testing.T) {
	t.Parallel()
	repo := newFakeRepo()
	s := newTestService(repo)
	c, err := s.CreateChannel(context.Background(), "w-1", "u-1", "general")
	require.NoError(t, err)
	at := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	gone := at.Add(time.Hour)
	repo.messages["m-1"] = &Message{ID: "m-1", ConversationID: c.ID, AuthorID: "bot-1", AuthorKind: AuthorBot, AuthorName: "CI", Body: "build **passed**", CreatedAt: at}
	repo.messages["m-2"] = &Message{ID: "m-2", ConversationID: c.ID, AuthorID: "u-2", AuthorKind: AuthorUser, Body: "never mind", CreatedAt: at.Add(time.Minute), DeletedAt: &gone}

	got, err := s.ListConversations(context.Background(), "w-1", "u-1")
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, &at, got[0].LastMessageAt)
	assert.Equal(t, []string{"build passed", "bot-1", "bot", "CI"}, []string{got[0].LastMessage, got[0].LastAuthorID, string(got[0].LastAuthorKind), got[0].LastAuthorName})

	repo.lastMessagesErr = errors.New("disk")
	_, err = s.ListConversations(context.Background(), "w-1", "u-1")
	assert.ErrorIs(t, err, repo.lastMessagesErr)
}
