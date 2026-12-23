-- name: InsertCallTranscript :exec
INSERT INTO call_transcripts (id, conversation_id, meeting_id, room_sid, sent_to, started_by, started_at, summary_agent) VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetCallTranscript :one
SELECT * FROM call_transcripts WHERE id = ?;

-- name: ListConversationTranscripts :many
SELECT * FROM call_transcripts WHERE conversation_id = ? AND meeting_id = '' ORDER BY started_at DESC, id DESC LIMIT ? OFFSET ?;

-- name: CountConversationTranscripts :one
SELECT COUNT(*) FROM call_transcripts WHERE conversation_id = ? AND meeting_id = '';

-- name: ListMeetingTranscripts :many
SELECT * FROM call_transcripts WHERE meeting_id = sqlc.arg(meeting_id) AND meeting_id != '' ORDER BY started_at DESC, id DESC LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: CountMeetingTranscripts :one
SELECT COUNT(*) FROM call_transcripts WHERE meeting_id = sqlc.arg(meeting_id) AND meeting_id != '';

-- name: EndCallTranscript :execrows
UPDATE call_transcripts SET ended_at = ?, end_reason = ?, left_out = ? WHERE id = ? AND ended_at IS NULL;

-- name: ReadyCallTranscript :execrows
UPDATE call_transcripts SET ready_at = ?, missed = ?, left_out = ? WHERE id = ? AND ready_at IS NULL;

-- name: ListUnreadyTranscripts :many
SELECT * FROM call_transcripts WHERE ready_at IS NULL;

-- name: CutOffCallTranscript :exec
UPDATE call_transcripts SET ended_at = COALESCE(ended_at, sqlc.arg(at)), ready_at = sqlc.arg(at),
    end_reason = CASE WHEN end_reason = '' THEN sqlc.arg(reason) ELSE end_reason END WHERE id = sqlc.arg(id);

-- name: DeleteCallTranscript :exec
DELETE FROM call_transcripts WHERE id = ?;

-- name: PurgeCallTranscripts :execrows
-- One with a summary stays, without its lines.
DELETE FROM call_transcripts WHERE started_at < ? AND summary = '';

-- name: PurgeTranscriptLines :exec
DELETE FROM call_transcript_lines WHERE ts < ?;

-- name: BeginCallSummary :execrows
UPDATE call_transcripts SET summary_state = 'writing', summary_error = '', summary_by = ?, summary_at = ? WHERE id = ? AND summary_state NOT IN ('writing', 'clearing');

-- name: EndCallSummary :execrows
UPDATE call_transcripts SET summary_state = sqlc.arg(state), summary = COALESCE(NULLIF(CAST(sqlc.arg(summary) AS TEXT), ''), summary),
    summary_error = sqlc.arg(error), summary_at = sqlc.arg(at) WHERE id = sqlc.arg(id) AND summary_state = 'writing';

-- name: ListWritingSummaries :many
SELECT * FROM call_transcripts WHERE summary_state = 'writing';

-- name: PutCallSummaryInNotes :exec
UPDATE call_transcripts SET summary_state = sqlc.arg(state), summary_error = sqlc.arg(error), summary_edited = MAX(summary_edited, CAST(sqlc.arg(edited) AS INTEGER))
WHERE id = sqlc.arg(id) AND summary_state = 'done';

-- name: ClearSummariesOfOptedOut :many
-- Only the ones written from their words; the text stays, shown to nobody, until it is out of the meeting's call notes.
UPDATE call_transcripts SET summary_state = 'clearing', summary_error = ''
WHERE conversation_id = sqlc.arg(conversation_id) AND room_sid = sqlc.arg(room_sid) AND summary_state != ''
  AND EXISTS (SELECT 1 FROM call_transcript_lines l WHERE l.transcript_id = call_transcripts.id AND l.user_id = sqlc.arg(user_id))
RETURNING *;

-- name: ListClearingSummaries :many
SELECT * FROM call_transcripts WHERE summary_state = 'clearing';

-- name: ClearedCallSummary :execrows
UPDATE call_transcripts SET summary_state = 'cleared', summary = '', summary_edited = MAX(summary_edited, CAST(sqlc.arg(edited) AS INTEGER)), summary_at = sqlc.arg(at)
WHERE id = sqlc.arg(id) AND summary_state = 'clearing';

-- name: PurgeCallOptOuts :exec
DELETE FROM call_opt_outs WHERE created_at < ?;

-- name: AddTranscriptLine :execrows
-- Refused in the same statement for whoever left themselves out meanwhile, and for a transcript deleted meanwhile.
INSERT INTO call_transcript_lines (id, transcript_id, user_id, ts, body)
SELECT sqlc.arg(id), t.id, sqlc.arg(user_id), sqlc.arg(ts), sqlc.arg(body) FROM call_transcripts t
WHERE t.id = sqlc.arg(transcript_id)
  AND NOT EXISTS (SELECT 1 FROM call_opt_outs o WHERE o.room_sid = t.room_sid AND o.user_id = sqlc.arg(user_id));

-- name: ListTranscriptLines :many
SELECT * FROM call_transcript_lines WHERE transcript_id = ? ORDER BY ts, id LIMIT ? OFFSET ?;

-- name: CountTranscriptLines :one
SELECT COUNT(*) FROM call_transcript_lines WHERE transcript_id = ?;

-- name: InsertCallOptOut :exec
INSERT INTO call_opt_outs (room_sid, user_id, conversation_id, created_at) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING;

-- name: NewestCallTranscript :one
SELECT * FROM call_transcripts WHERE conversation_id = ? ORDER BY started_at DESC, id DESC LIMIT 1;

-- name: CountOptedOutAsLeftOut :exec
-- A transcript still being written counts for itself as it is closed.
UPDATE call_transcripts SET left_out = left_out + 1
WHERE conversation_id = sqlc.arg(conversation_id) AND room_sid = sqlc.arg(room_sid) AND ready_at IS NOT NULL
  AND EXISTS (SELECT 1 FROM call_transcript_lines l WHERE l.transcript_id = call_transcripts.id AND l.user_id = sqlc.arg(user_id));

-- name: DeleteLinesOfOptedOut :exec
DELETE FROM call_transcript_lines WHERE user_id = sqlc.arg(user_id)
  AND transcript_id IN (SELECT id FROM call_transcripts WHERE conversation_id = sqlc.arg(conversation_id) AND room_sid = sqlc.arg(room_sid));

-- name: MoveCallTranscripts :exec
UPDATE call_transcripts SET room_sid = sqlc.arg(to_room) WHERE conversation_id = sqlc.arg(conversation_id) AND room_sid = sqlc.arg(from_room);

-- name: MoveCallOptOuts :exec
UPDATE OR REPLACE call_opt_outs SET room_sid = sqlc.arg(to_room) WHERE conversation_id = sqlc.arg(conversation_id) AND room_sid = sqlc.arg(from_room);

-- name: NewestCallOptOut :one
-- A room whose call was over is skipped: what someone chose there says nothing of the next call.
SELECT o.room_sid, o.created_at FROM call_opt_outs o WHERE o.conversation_id = sqlc.arg(conversation_id)
  AND NOT EXISTS (SELECT 1 FROM call_transcripts t WHERE t.conversation_id = o.conversation_id AND t.room_sid = o.room_sid AND t.end_reason = sqlc.arg(call_over))
ORDER BY o.created_at DESC LIMIT 1;

-- name: DateCallOptOuts :exec
UPDATE call_opt_outs SET created_at = sqlc.arg(at) WHERE conversation_id = sqlc.arg(conversation_id) AND room_sid = sqlc.arg(room_sid) AND created_at < sqlc.arg(at);

-- name: ListCallOptOuts :many
SELECT user_id FROM call_opt_outs WHERE room_sid = ?;

-- name: GetSpeechService :one
SELECT * FROM speech_service WHERE id = 1;

-- name: SetSpeechService :exec
INSERT INTO speech_service (id, url, model, api_key, updated_by, updated_at) VALUES (1, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET url = excluded.url, model = excluded.model, api_key = excluded.api_key,
    updated_by = excluded.updated_by, updated_at = excluded.updated_at;

-- name: DeleteSpeechService :exec
DELETE FROM speech_service WHERE id = 1;
