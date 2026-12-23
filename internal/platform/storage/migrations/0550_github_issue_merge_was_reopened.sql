-- Whether GitHub already called the issue reopened when Nexul first sent its close, so only a later reopening is taken for
-- someone undoing that close (ADR 0578).
ALTER TABLE github_issue_merges ADD COLUMN was_reopened INTEGER NOT NULL DEFAULT 0;
