-- name: GetOldRunMasking :one
SELECT * FROM old_run_masking;

-- name: ListOldRunsToMask :many
SELECT id, activity, last_error, custom_instructions, COALESCE(question, '') AS question FROM play_trails WHERE id > sqlc.arg(after_id) ORDER BY id LIMIT sqlc.arg(most);

-- name: ListOldRepliesToMask :many
-- An agent's replies; a note, which holds a file, is left as message_post leaves it. An edited message is left: the person
-- it was posted for may have written it anew.
SELECT id, body, COALESCE(handoffs, '') AS handoffs FROM messages
WHERE id > sqlc.arg(after_id) AND author_kind = 'agent' AND attachment_id IS NULL AND edited_at IS NULL ORDER BY id LIMIT sqlc.arg(most);

-- name: ListOldLinesToMask :many
-- Nexul's own lines that repeat why a run or an Agent turn failed, by how each has ever begun. Any other line of its own can
-- hold what a person wrote, such as a call's name, and is left.
SELECT id, body, COALESCE(handoffs, '') AS handoffs FROM messages
WHERE id > sqlc.arg(after_id) AND author_kind = 'system' AND attachment_id IS NULL AND edited_at IS NULL
  AND (body GLOB 'Run failed: *' OR body GLOB 'Agent turn failed*' OR body GLOB '@Agent couldn''t start: *'
    OR body GLOB 'The Agent could not answer the agent''s question above: *' OR body GLOB 'The steer from * did not reach the run: *'
    OR body GLOB 'This run''s thread is gone from T3 Code, and the play didn''t start again: *')
ORDER BY id LIMIT sqlc.arg(most);

-- name: MaskOldRun :execrows
-- Only over the text that was read: a run still going may have saved a step since.
UPDATE play_trails SET activity = sqlc.arg(activity), last_error = sqlc.arg(last_error), custom_instructions = sqlc.arg(custom_instructions),
    question = CASE WHEN question IS NULL THEN NULL ELSE sqlc.arg(question) END
WHERE id = sqlc.arg(id) AND activity = sqlc.arg(was_activity) AND last_error = sqlc.arg(was_last_error)
  AND custom_instructions = sqlc.arg(was_custom_instructions) AND COALESCE(question, '') = sqlc.arg(was_question);

-- name: MaskOldReply :execrows
UPDATE messages SET body = sqlc.arg(body), handoffs = CASE WHEN handoffs IS NULL THEN NULL ELSE sqlc.arg(handoffs) END
WHERE id = sqlc.arg(id) AND body = sqlc.arg(was_body) AND COALESCE(handoffs, '') = sqlc.arg(was_handoffs);

-- name: CountMaskedOldRow :exec
UPDATE old_run_masking SET rows_changed = rows_changed + 1, secrets_masked = secrets_masked + sqlc.arg(secrets);

-- name: AdvanceOldRunMasking :exec
UPDATE old_run_masking SET stage = sqlc.arg(stage), after_id = sqlc.arg(after_id), rows_checked = rows_checked + sqlc.arg(checked),
    rows_skipped = rows_skipped + sqlc.arg(skipped), finished_at = sqlc.arg(finished_at);

-- name: ListStacksToLearn :many
SELECT * FROM stacks;
