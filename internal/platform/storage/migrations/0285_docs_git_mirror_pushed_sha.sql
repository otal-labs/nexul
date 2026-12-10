-- The commit the docs mirror last pushed: a nexul/docs branch whose tip is any other commit is a person's, and is never
-- pushed over (ADR 0301). Empty until the first push lands.
ALTER TABLE docs_git_mirrors ADD COLUMN pushed_sha TEXT NOT NULL DEFAULT '';
