-- The machines a stack moved away from whose containers of it are still to be stopped (ADR 0593); a row goes once they are.
CREATE TABLE left_stack_copies (
    stack_id  TEXT NOT NULL,
    machine   TEXT NOT NULL,
    slug      TEXT NOT NULL,
    deploy_id TEXT NOT NULL,
    since     INTEGER NOT NULL,
    PRIMARY KEY (stack_id, machine)
) WITHOUT ROWID;
