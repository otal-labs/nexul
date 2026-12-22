-- A terminal or a command that ran inside a stack's container says which: the stack, its name then, and the container.
ALTER TABLE runner_shell_jobs ADD COLUMN stack_id TEXT NOT NULL DEFAULT '';
ALTER TABLE runner_shell_jobs ADD COLUMN stack_name TEXT NOT NULL DEFAULT '';
ALTER TABLE runner_shell_jobs ADD COLUMN container TEXT NOT NULL DEFAULT '';
