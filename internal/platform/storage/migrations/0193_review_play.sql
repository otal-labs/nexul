-- The heads of pull requests a review play commented on, one review per head (ADR 0219).
CREATE TABLE IF NOT EXISTS ticket_pr_reviews (
    pr_owner    TEXT    NOT NULL,
    pr_repo     TEXT    NOT NULL,
    pr_number   INTEGER NOT NULL,
    head_sha    TEXT    NOT NULL,
    ticket_id   TEXT    NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    comment_url TEXT    NOT NULL,
    reviewer_id TEXT    NOT NULL,
    created_at  INTEGER NOT NULL,
    PRIMARY KEY (pr_owner, pr_repo, pr_number, head_sha)
);
-- Serves the cascade when a ticket is deleted.
CREATE INDEX IF NOT EXISTS idx_ticket_pr_reviews_ticket ON ticket_pr_reviews(ticket_id);

-- Workspaces from before it get "Review with AI" under its built-in key; new workspaces get it from SeedDefaults. Its
-- label is the first of "Review with AI", " (2)", " (3)" no play holds in any case, since labels are unique per workspace.
WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 1000)
INSERT INTO plays (id, workspace_id, label, type, description, instructions, enabled, show_when_stage, excluded_project_ids, builtin_key, created_by, created_at, updated_at)
SELECT lower(hex(randomblob(16))), w.id,
    (SELECT iif(n.i = 1, 'Review with AI', 'Review with AI (' || n.i || ')') AS label FROM n
        WHERE NOT EXISTS (SELECT 1 FROM plays p WHERE p.workspace_id = w.id
            AND p.label = iif(n.i = 1, 'Review with AI', 'Review with AI (' || n.i || ')') COLLATE NOCASE)
        ORDER BY n.i LIMIT 1),
    'ticket', 'Reviews the ticket''s open pull request at its exact head, read-only, and posts one advisory comment on it.', 'Review this ticket''s pull request as a second reader who did not write it, and post one advisory comment.

1. Read the ticket with `ticket_get` and its thread with `message_list`. The open pull requests linked to it and the head commit each is pinned to are named below; with none, stop and say so.
2. In the project checkout you are running in, fetch the pinned head and check it out detached, then read its diff against the base branch named below. Review that commit only. This play only reads: never commit, push, merge, approve, close or edit the pull request or its branch, and never move or edit the ticket.
3. Check the change against the ticket''s acceptance criteria and the project''s memories: what is missing, wrong, untested or risky. Run the project''s tests where that is quick. Each finding names the file and line and what goes wrong; leave nits out.
4. Post one comment per pull request with `ticket_review_report`, passing the ticket, the pinned `head_sha` and your findings as `body`, whose first line is the verdict: looks good, or needs changes. When it is refused because the head moved or that head was already reviewed, post nothing more and say so.

Reply with the verdict, each finding in one line, and the comment''s link.',
    1, 'review', '[]', 'review-with-ai', '', CAST(strftime('%s', 'now') AS INTEGER), CAST(strftime('%s', 'now') AS INTEGER)
FROM workspaces w
WHERE NOT EXISTS (SELECT 1 FROM plays p WHERE p.workspace_id = w.id AND p.builtin_key = 'review-with-ai');

-- Its text is the built-in default, version 1, as a seeded play's is.
INSERT OR IGNORE INTO play_instruction_versions (play_id, version, body, editor_ids, via, builtin_default, created_at)
SELECT p.id, 1, p.instructions, '[]', '', 1, p.created_at
FROM plays p
WHERE p.builtin_key = 'review-with-ai';

-- Its auto play reviews a ticket that enters review with a linked pull request, as whoever moved it; switched off.
INSERT INTO auto_plays (id, play_id, workspace_id, enabled, moment, moment_stage, schedule, conditions, priority, once_within_minutes, run_on, run_as, memory_ids, one_at_a_time, resource, created_by, created_at, updated_at)
SELECT lower(hex(randomblob(16))), p.id, p.workspace_id, 0, 'ticket.entered_stage', 'review', NULL,
    '{"match":"all","groups":[{"match":"all","rules":[{"field":"linked_pr","op":"set"}]}]}',
    '{"rules":[],"otherwise":"normal"}', 0, 'causer', '', '[]', 0, '', '',
    CAST(strftime('%s', 'now') AS INTEGER), CAST(strftime('%s', 'now') AS INTEGER)
FROM plays p
WHERE p.builtin_key = 'review-with-ai' AND NOT EXISTS (SELECT 1 FROM auto_plays a WHERE a.play_id = p.id);
