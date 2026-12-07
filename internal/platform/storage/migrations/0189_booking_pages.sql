-- Booking pages (ADR 0217): a member's public page outside people book a call on, and each booking made there. A
-- booking's time and whether it is off live on the meeting it made.

-- hours is a JSON array of {day, start, end}: day 0 is Sunday, start and end are HH:MM in the page's timezone.
CREATE TABLE IF NOT EXISTS booking_pages (
    user_id          TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    workspace_id     TEXT NOT NULL DEFAULT '',
    slug             TEXT NOT NULL UNIQUE,
    enabled          INTEGER NOT NULL DEFAULT 0,
    timezone         TEXT NOT NULL DEFAULT 'UTC',
    hours            TEXT NOT NULL DEFAULT '[]',
    duration_minutes INTEGER NOT NULL DEFAULT 30,
    buffer_minutes   INTEGER NOT NULL DEFAULT 0,
    notice_minutes   INTEGER NOT NULL DEFAULT 240,
    link             TEXT NOT NULL DEFAULT '',
    email            TEXT NOT NULL DEFAULT '',
    created_at       INTEGER NOT NULL,
    updated_at       INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS bookings (
    id         TEXT PRIMARY KEY,
    meeting_id TEXT NOT NULL UNIQUE REFERENCES meetings(id) ON DELETE CASCADE,
    user_id    TEXT NOT NULL,
    name       TEXT NOT NULL,
    company    TEXT NOT NULL DEFAULT '',
    email      TEXT NOT NULL,
    note       TEXT NOT NULL DEFAULT '',
    timezone   TEXT NOT NULL DEFAULT 'UTC',
    created_at INTEGER NOT NULL
);
-- A page's bookings in the last day, for its daily cap.
CREATE INDEX IF NOT EXISTS idx_bookings_user_created ON bookings(user_id, created_at, id);

-- A person's meetings in every workspace, the busy time a booking page leaves out.
CREATE INDEX IF NOT EXISTS idx_meetings_organiser_start ON meetings(organiser_id, starts_at, id);
