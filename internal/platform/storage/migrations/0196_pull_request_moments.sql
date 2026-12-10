-- A pull request moment's queued run names the pull request and the head it happened on, so it is skipped once the
-- head moves, and carries the failing checks or the review's text into the run (ADR 0223).
ALTER TABLE play_queue ADD COLUMN pull_request INTEGER NOT NULL DEFAULT 0;
ALTER TABLE play_queue ADD COLUMN head_sha TEXT NOT NULL DEFAULT '';
ALTER TABLE play_queue ADD COLUMN wake TEXT NOT NULL DEFAULT '';

-- Workspaces from before pull request moments get "Fix PR with AI" here, under its built-in key; new workspaces get it
-- from SeedDefaults. Its label is the first of "Fix PR with AI", " (2)", " (3)" no play holds in any case.
WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 1000)
INSERT INTO plays (id, workspace_id, label, type, description, instructions, enabled, show_when_stage, excluded_project_ids, builtin_key, created_by, created_at, updated_at)
SELECT lower(hex(randomblob(16))), w.id,
    (SELECT iif(n.i = 1, 'Fix PR with AI', 'Fix PR with AI (' || n.i || ')') AS label FROM n
        WHERE NOT EXISTS (SELECT 1 FROM plays p WHERE p.workspace_id = w.id
            AND p.label = iif(n.i = 1, 'Fix PR with AI', 'Fix PR with AI (' || n.i || ')') COLLATE NOCASE)
        ORDER BY n.i LIMIT 1),
    'ticket', 'Fixes the ticket''s open pull request when a check fails or a reviewer asks for changes, and pushes to the same branch.',
    'The ticket''s pull request needs another pass: a check failed on its head, or a reviewer asked for changes. What woke this run is below: the failing checks with their links, or the review''s text. Check out the pull request''s own branch and work there; never open a second pull request. If the branch''s head is no longer the commit named below, someone pushed since: stop and say so. For a failed check, read why it failed from its log on the repository host (for GitHub, `gh run view --log-failed` or the check''s link), reproduce it locally with the project''s own command, and fix the cause; never skip, disable or loosen a test or a check to make it pass. For a review, read every comment of the review on the diff as well as its text, and address each one; when you disagree with one, reply on the pull request with your reason instead of changing the code. Run the project''s checks for the paths you touched, commit, and push to the pull request''s branch. Reply with what was wrong and what you changed, in a sentence or two, and say plainly when you could not fix it.',
    1, 'review', '[]', 'fix-pr', '', strftime('%s','now'), strftime('%s','now')
FROM workspaces w
WHERE NOT EXISTS (SELECT 1 FROM plays p WHERE p.workspace_id = w.id AND p.builtin_key = 'fix-pr');

-- Its two auto plays wait for a failed check and a review asking for changes, off until someone switches them on.
INSERT INTO auto_plays (id, play_id, workspace_id, enabled, moment, moment_stage, run_on, once_within_minutes, one_at_a_time, created_by, created_at, updated_at)
SELECT lower(hex(randomblob(16))), p.id, p.workspace_id, 0, m.moment, NULL, 'developer', 60, 1, '',
    strftime('%s','now'), strftime('%s','now')
FROM plays p, (SELECT 'ticket.ci_failed' AS moment UNION ALL SELECT 'ticket.changes_requested') m
WHERE p.builtin_key = 'fix-pr' AND NOT EXISTS (SELECT 1 FROM auto_plays a WHERE a.play_id = p.id);

-- A pull request moment reads the tickets linking one pull request; the primary key starts with the ticket.
CREATE INDEX IF NOT EXISTS idx_ticket_pr_links_pr ON ticket_pr_links(pr_owner, pr_repo, pr_number);
