package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/transcripts"
)

func TestTranscriptLine_OnAnInstanceWithoutAnAddress_LinksIntoItsWorkspace(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	payload, err := json.Marshal(transcripts.NotesReadyEvent{ConversationID: f.channel.ID, TranscriptID: "tr-1", StartedBy: uOwner, Lines: 1})
	require.NoError(t, err)
	handle := transcriptLineHandler(f.svc.chatSvc, f.svc.workspaceLinks)

	require.NoError(t, handle(t.Context(), eventbus.Event{ID: "e-1", Topic: transcripts.TopicNotesReady, Payload: payload}))

	ws, err := f.store.Workspaces.Get(t.Context(), f.channel.WorkspaceID)
	require.NoError(t, err)
	bodies := channelMessages(t, f)
	require.NotEmpty(t, bodies)
	found := ""
	for _, m := range bodies {
		found += m.Body
	}
	assert.Contains(t, found, ": /"+ws.Slug+"/transcripts/tr-1")
}
