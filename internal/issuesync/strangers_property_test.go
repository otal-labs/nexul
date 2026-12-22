package issuesync

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/fence/fencetest"
)

// TestHandleMessageEvent_WhateverAStrangerPosted_StaysOnTheInstance: a message no member wrote is never pushed to
// GitHub, where it would stand as the person's own comment.
func TestHandleMessageEvent_WhateverAStrangerPosted_StaysOnTheInstance(t *testing.T) {
	f := linkedFixture(t)
	for i, a := range fencetest.Strangers() {
		payload := fmt.Sprintf(`{"message":{"id":"m-%d","conversation_id":"c-1","author_kind":%q,"via":%q}}`, i, a.Kind, a.Via)
		require.NoError(t, f.svc.HandleMessageEvent(t.Context(), event(TopicMessageCreated, payload)))
	}
	require.Empty(t, f.repo.commentPushes)
	require.NoError(t, f.svc.HandleMessageEvent(t.Context(), event(TopicMessageCreated, `{"message":{"id":"m-own","conversation_id":"c-1","author_kind":"user"}}`)))
	require.Contains(t, f.repo.commentPushes, "m-own", "a member's own message goes")
}
