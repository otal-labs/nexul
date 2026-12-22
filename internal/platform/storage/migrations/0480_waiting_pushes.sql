-- The newest push of a stack that came while a deploy of it, deploy_id, was under way. It goes when a deploy of its commit
-- is created, and with its stack.
CREATE TABLE IF NOT EXISTS waiting_pushes (
    stack_id   TEXT    PRIMARY KEY REFERENCES stacks(id) ON DELETE CASCADE,
    ref        TEXT    NOT NULL,
    rule_name  TEXT    NOT NULL,
    deploy_id  TEXT    NOT NULL,
    created_at INTEGER NOT NULL
);
