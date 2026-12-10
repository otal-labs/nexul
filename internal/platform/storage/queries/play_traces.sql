-- name: GetPlayTracesEnabled :one
SELECT enabled FROM play_trace_settings WHERE id = 1;

-- name: SetPlayTracesEnabled :exec
INSERT INTO play_trace_settings (id, enabled, updated_by, updated_at) VALUES (1, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET enabled = excluded.enabled, updated_by = excluded.updated_by, updated_at = excluded.updated_at;
