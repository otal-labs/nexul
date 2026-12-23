package storage_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/modelservice"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/transcripts"
)

func TestCallTranscripts_AnOptOutOutlivesTheWriteAndTheRestart(t *testing.T) {
	ctx, db := context.Background(), migrated.DB(t)
	store := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	r := store.CallTranscripts
	_, err := db.ExecContext(ctx, `INSERT INTO users (id, login, created_at, updated_at) VALUES ('u-1', 'alice', 0, 0)`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO conversations (id, workspace_id, kind, created_by, created_at, updated_at) VALUES ('c-1', 'workspace-default', 'voice_channel', 'u-1', 0, 0)`)
	require.NoError(t, err)
	now := time.Now().UTC().Truncate(time.Second)
	add := func(id, room, meeting string, at time.Time) {
		require.NoError(t, r.Insert(ctx, transcripts.Transcript{ID: id, ConversationID: "c-1", RoomSID: room, MeetingID: meeting, StartedBy: "u-1", StartedAt: at}))
	}
	say := func(id, line, who string) {
		require.NoError(t, r.AddLine(ctx, id, transcripts.Line{ID: line, UserID: who, SpokenAt: now, Text: "words"}))
	}
	said := func(id string) (who []string) {
		lines, total, err := r.Lines(ctx, id, paging.Window{Limit: 10})
		require.NoError(t, err)
		require.Len(t, lines, total)
		for _, l := range lines {
			who = append(who, l.UserID)
		}
		return who
	}
	add("t-old", "RM_0", "", now.Add(-91*24*time.Hour))
	add("t-1", "RM_1", "", now.Add(-time.Hour))
	add("t-2", "RM_1", "m-1", now)
	say("t-old", "l-0", "bob")
	say("t-1", "l-1", "alice")
	say("t-1", "l-2", "bob")
	say("gone", "l-3", "bob")

	require.NoError(t, r.Ready(ctx, "t-1", now, 0, 0, func(int) eventbus.OutboxEvent {
		return eventbus.OutboxEvent{ID: "e-1", Topic: transcripts.TopicNotesReady, Payload: struct{}{}}
	}))
	newest, err := r.Newest(ctx, "c-1")
	require.NoError(t, err)
	assert.Equal(t, "t-2", newest.ID, "a meeting's too")
	// A summary is taken away by whoever's words it was written from, and its text goes once it is out of the call notes.
	require.NoError(t, r.BeginSummary(ctx, "t-1", "u-1", now))
	gone, err := r.OptOut(ctx, "c-1", "RM_1", "carol", now)
	require.NoError(t, err)
	assert.Empty(t, gone, "none of carol's words are in it")
	gone, err = r.OptOut(ctx, "c-1", "RM_1", "bob", now)
	require.NoError(t, err)
	require.Len(t, gone, 1)
	stored, err := r.EndSummary(ctx, "t-1", transcripts.Summary{State: transcripts.SummaryDone, Text: "Bob ships", At: now})
	require.NoError(t, err)
	assert.False(t, stored, "one that comes back after the opt-out")
	require.ErrorIs(t, r.BeginSummary(ctx, "t-1", "u-1", now), apperrs.ErrConflict)
	left, err := r.Clearing(ctx)
	require.NoError(t, err)
	assert.Len(t, left, 1, "a server that stops here goes on with it")
	require.NoError(t, r.Cleared(ctx, "t-1", true, now))
	cleared, err := r.Get(ctx, "t-1")
	require.NoError(t, err)
	assert.True(t, cleared.Summary.MayRemain)
	for id, want := range map[string]int{"t-1": 1, "t-2": 0, "t-old": 0} {
		got, err := r.Get(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, want, got.LeftOut, "%s: one whose words went is left out of a complete transcript", id)
	}
	say("t-2", "l-4", "bob")
	say("t-2", "l-5", "alice")
	assert.Equal(t, []string{"alice"}, said("t-1"))
	assert.Equal(t, []string{"alice"}, said("t-2"), "a line that comes back after the opt-out")
	assert.Equal(t, []string{"bob"}, said("t-old"), "another call")

	require.NoError(t, r.MoveRoom(ctx, "c-1", "RM_1", "RM_2"))
	out, err := r.OptedOut(ctx, "RM_2")
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"bob", "carol"}, out, "the call goes on in another room")
	say("t-2", "l-6", "bob")
	assert.Equal(t, []string{"alice"}, said("t-2"), "a line that comes back after the move")

	list, total, err := r.OfConversation(ctx, "c-1", paging.Window{Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, 2, total, "a meeting's transcript is not in the channel's list")
	assert.Equal(t, "t-1", list[0].ID)

	var cut []string
	require.NoError(t, r.End(ctx, "t-1", now, transcripts.EndCallOver, 1))
	require.NoError(t, r.CutOff(ctx, now, transcripts.EndRestart, func(x transcripts.Transcript) []eventbus.OutboxEvent {
		cut = append(cut, x.ID)
		return nil
	}))
	assert.ElementsMatch(t, []string{"t-old", "t-2"}, cut)
	got, err := r.Get(ctx, "t-1")
	require.NoError(t, err)
	assert.Equal(t, transcripts.EndCallOver, got.EndReason)
	assert.NotNil(t, got.ReadyAt)

	// A summary outlives its transcript's lines, a failed one leaves the text before it, and a restart ends one half written.
	add("t-sum", "RM_0", "", now.Add(-91*24*time.Hour))
	require.NoError(t, r.AddLine(ctx, "t-sum", transcripts.Line{ID: "l-9", UserID: "alice", SpokenAt: now.Add(-91 * 24 * time.Hour), Text: "words"}))
	require.NoError(t, r.BeginSummary(ctx, "t-sum", "u-1", now))
	require.ErrorIs(t, r.BeginSummary(ctx, "t-sum", "u-1", now), apperrs.ErrConflict)
	_, err = r.EndSummary(ctx, "t-sum", transcripts.Summary{State: transcripts.SummaryDone, Text: "Ship Friday", At: now})
	require.NoError(t, err)
	require.NoError(t, r.BeginSummary(ctx, "t-sum", "u-1", now))
	require.NoError(t, r.CutOff(ctx, now, transcripts.EndRestart, func(transcripts.Transcript) []eventbus.OutboxEvent { return nil }))

	n, err := r.Purge(ctx, now.Add(-transcripts.Retention))
	require.NoError(t, err)
	assert.EqualValues(t, 1, n)
	_, err = r.Get(ctx, "t-old")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	kept, err := r.Get(ctx, "t-sum")
	require.NoError(t, err)
	assert.Equal(t, "Ship Friday", kept.Summary.Text)
	assert.Equal(t, transcripts.SummaryFailed, kept.Summary.State)
	assert.Empty(t, said("t-sum"))
	out, err = r.OptedOut(ctx, "RM_2")
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"bob", "carol"}, out)
	_, _, err = r.NewestOptOut(ctx, "c-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "t-1's call was over")
	_, err = r.OptOut(ctx, "c-1", "RM_3", "bob", now)
	require.NoError(t, err)
	room, at, err := r.NewestOptOut(ctx, "c-1")
	require.NoError(t, err)
	assert.Equal(t, []any{"RM_3", now}, []any{room, at})

	add("t-3", "RM_3", "", now)
	require.NoError(t, r.End(ctx, "t-3", now.Add(time.Hour), transcripts.EndCallOver, 0))
	require.NoError(t, r.Delete(ctx, "t-3"))
	_, at, err = r.NewestOptOut(ctx, "c-1")
	require.NoError(t, err)
	assert.Equal(t, now, at, "a call that was over keeps nobody out of the next")
	add("t-4", "RM_3", "", now)
	require.NoError(t, r.End(ctx, "t-4", now.Add(time.Hour), transcripts.EndConnection, 0))
	require.NoError(t, r.Delete(ctx, "t-4"))
	_, at, err = r.NewestOptOut(ctx, "c-1")
	require.NoError(t, err)
	assert.Equal(t, now.Add(time.Hour), at)
	require.ErrorIs(t, r.Delete(ctx, "t-4"), apperrs.ErrNotFound)

	want := transcripts.SpeechService{Settings: modelservice.Settings{URL: "https://speech.example.com/v1", Model: "m", Key: "k"}, UpdatedBy: "u-1", UpdatedAt: now}
	require.NoError(t, r.SetSpeechService(ctx, want))
	st, err := r.SpeechService(ctx)
	require.NoError(t, err)
	assert.Equal(t, want, st)
	var sealed string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT api_key FROM speech_service`).Scan(&sealed))
	assert.NotContains(t, sealed, "k\"")
	assert.NotEqual(t, "k", sealed)
	other, err := storage.New(db, []byte("another-key-another-key-another!")).CallTranscripts.SpeechService(ctx)
	require.NoError(t, err)
	assert.False(t, other.Set(), "off until the Owner enters the key again")
}
