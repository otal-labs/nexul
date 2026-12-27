-- How many days a feedback board keeps an archived request and what ties a post to its visitor; 0 keeps both for good, as every
-- board from before does until its owner picks a time (ADR 0287).
ALTER TABLE feedback_boards ADD COLUMN keep_days INTEGER NOT NULL DEFAULT 0;
