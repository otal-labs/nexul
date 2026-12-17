-- name: AppendCollabUpdate :one
INSERT INTO collab_updates (seq, doc_id, kind, actor_id, payload, created_at) VALUES (
  MAX((SELECT COALESCE(MAX(seq), 0) FROM collab_updates), (SELECT COALESCE(MAX(last_seq), 0) FROM collab_sessions WHERE doc_id = sqlc.arg(doc_id))) + 1,
  sqlc.arg(doc_id), sqlc.arg(kind), sqlc.arg(actor_id), sqlc.arg(payload), sqlc.arg(created_at)
) RETURNING seq;

-- name: TouchCollabSession :exec
INSERT INTO collab_sessions (doc_id, last_seq, last_commit_at) VALUES (?, ?, ?)
ON CONFLICT(doc_id) DO UPDATE SET last_seq = excluded.last_seq;

-- name: GetLatestCollabSnapshot :one
SELECT * FROM collab_updates WHERE doc_id = ? AND kind = 'snapshot' ORDER BY seq DESC LIMIT 1;

-- name: GetLatestCollabSnapshotSeq :one
SELECT CAST(COALESCE(MAX(seq), 0) AS INTEGER) FROM collab_updates WHERE doc_id = ? AND kind = 'snapshot';

-- name: ListCollabIncrements :many
SELECT * FROM collab_updates WHERE doc_id = ? AND kind = 'update' ORDER BY seq;

-- name: GetCollabSessionSeq :one
SELECT last_seq FROM collab_sessions WHERE doc_id = ?;

-- name: DeleteCollabUpdates :exec
DELETE FROM collab_updates WHERE doc_id = ?;

-- name: BumpCollabSessionSeq :one
INSERT INTO collab_sessions (doc_id, last_seq, last_commit_at) VALUES (
  sqlc.arg(doc_id),
  MAX((SELECT COALESCE(MAX(seq), 0) FROM collab_updates), (SELECT COALESCE(MAX(last_seq), 0) FROM collab_sessions WHERE doc_id = sqlc.arg(doc_id))) + 1,
  sqlc.arg(last_commit_at)
) ON CONFLICT(doc_id) DO UPDATE SET last_seq = excluded.last_seq
RETURNING last_seq;

-- name: DeleteCollabUpdatesASnapshotHolds :exec
DELETE FROM collab_updates WHERE doc_id = sqlc.arg(doc_id) AND seq < sqlc.arg(snapshot_seq)
  AND (kind = 'snapshot' OR seq <= sqlc.arg(base_seq));
