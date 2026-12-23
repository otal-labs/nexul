-- destructive: the container removals that wait for a machine that no longer exists. They name containers alone, so a new machine
-- of that name would remove what runs there under them. Deleting a machine forgets its own; these are from before it did.
DELETE FROM pending_stack_teardowns WHERE NOT EXISTS (SELECT 1 FROM machines AS m WHERE m.name = pending_stack_teardowns.machine);
