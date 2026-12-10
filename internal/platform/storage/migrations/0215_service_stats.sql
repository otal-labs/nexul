-- Each stack service's CPU (thousandths of a core) and memory (bytes), summed over its containers on the machine. Grain
-- 60 is one row a minute, kept two hours; grain 900 is one row per 15 minutes holding each measure's worst minute, kept 7
-- days. A machine's runner reports at most 64 containers a minute, and each write prunes its stacks through this key:
-- ADR 0244 has the arithmetic. The primary key serves every read and the prune: one stack's range at one grain.
CREATE TABLE IF NOT EXISTS service_stats (
    stack_id       TEXT    NOT NULL REFERENCES stacks(id) ON DELETE CASCADE,
    grain          INTEGER NOT NULL,
    minute         INTEGER NOT NULL,
    service        TEXT    NOT NULL,
    cpu_millicores INTEGER NOT NULL,
    memory_used    INTEGER NOT NULL,
    memory_limit   INTEGER NOT NULL,
    PRIMARY KEY (stack_id, grain, minute, service)
) WITHOUT ROWID;
