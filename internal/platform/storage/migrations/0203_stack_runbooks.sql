-- A stack's runbooks: docs of its project that hold the team's steps for it. No stack has one yet, so nothing to
-- backfill. Deleting the stack or the doc drops the link.
CREATE TABLE IF NOT EXISTS stack_runbooks (
    stack_id   TEXT    NOT NULL REFERENCES stacks(id) ON DELETE CASCADE,
    doc_id     TEXT    NOT NULL REFERENCES docs(id) ON DELETE CASCADE,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (stack_id, doc_id)
) WITHOUT ROWID;

-- Serves the cascade when a doc is deleted, which would otherwise scan every stack's links.
CREATE INDEX IF NOT EXISTS idx_stack_runbooks_doc ON stack_runbooks(doc_id);
