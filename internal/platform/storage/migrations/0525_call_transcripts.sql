-- The transcript of a call someone switched notes on in (ADR 0555). ready_at is set once the last speech sent has come back.
-- Sound is never stored: a row holds text alone.
CREATE TABLE IF NOT EXISTS call_transcripts (
    id              TEXT    PRIMARY KEY,
    conversation_id TEXT    NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    meeting_id      TEXT    NOT NULL DEFAULT '',
    room_sid        TEXT    NOT NULL,
    sent_to         TEXT    NOT NULL,
    started_by      TEXT    NOT NULL,
    started_at      INTEGER NOT NULL,
    ended_at        INTEGER,
    ready_at        INTEGER,
    end_reason      TEXT    NOT NULL DEFAULT '',
    left_out        INTEGER NOT NULL DEFAULT 0,
    missed          INTEGER NOT NULL DEFAULT 0
);
-- Serves a conversation's list, newest first, and the cascade from it.
CREATE INDEX IF NOT EXISTS idx_call_transcripts_conversation ON call_transcripts(conversation_id, started_at, id);
-- Serves a meeting's list.
CREATE INDEX IF NOT EXISTS idx_call_transcripts_meeting ON call_transcripts(meeting_id, started_at, id) WHERE meeting_id != '';
-- Serves the 90-day sweep.
CREATE INDEX IF NOT EXISTS idx_call_transcripts_started ON call_transcripts(started_at);
-- Serves a start's look for the transcripts a restart cut off.
CREATE INDEX IF NOT EXISTS idx_call_transcripts_unready ON call_transcripts(id) WHERE ready_at IS NULL;

-- ts is when they began to speak, in milliseconds.
CREATE TABLE IF NOT EXISTS call_transcript_lines (
    id            TEXT    PRIMARY KEY,
    transcript_id TEXT    NOT NULL REFERENCES call_transcripts(id) ON DELETE CASCADE,
    user_id       TEXT    NOT NULL,
    ts            INTEGER NOT NULL,
    body          TEXT    NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_call_transcript_lines_order ON call_transcript_lines(transcript_id, ts, id);

-- Who left themselves out of a call's notes: it holds for the room's whole life, through a restart and a second switch-on.
CREATE TABLE IF NOT EXISTS call_opt_outs (
    room_sid        TEXT    NOT NULL,
    user_id         TEXT    NOT NULL,
    conversation_id TEXT    NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    created_at      INTEGER NOT NULL,
    PRIMARY KEY (room_sid, user_id)
);
CREATE INDEX IF NOT EXISTS idx_call_opt_outs_conversation ON call_opt_outs(conversation_id);
CREATE INDEX IF NOT EXISTS idx_call_opt_outs_created ON call_opt_outs(created_at);

-- The one address the Owner set that turns speech into text; api_key is sealed.
CREATE TABLE IF NOT EXISTS speech_service (
    id         INTEGER PRIMARY KEY CHECK (id = 1),
    url        TEXT    NOT NULL,
    model      TEXT    NOT NULL,
    api_key    TEXT    NOT NULL DEFAULT '',
    updated_by TEXT    NOT NULL,
    updated_at INTEGER NOT NULL
);
