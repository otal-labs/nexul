-- Serves ListPairingOwnSessions (ADR 0401): whose run a session on a computer is, without reading every run there.
CREATE INDEX IF NOT EXISTS idx_play_trails_session ON play_trails(harness_session_id) WHERE harness_session_id != '';
