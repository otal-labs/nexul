-- The hash chain over audit rows (ADR 0273): NULL on every row written before, which reads as not chained; no backfill.
ALTER TABLE audit_log ADD COLUMN chain_seq INTEGER;
ALTER TABLE audit_log ADD COLUMN chain_hash TEXT;
ALTER TABLE audit_log ADD COLUMN chain_version INTEGER;
-- One row per position: a second writer extending the same head fails instead of forking the chain.
CREATE UNIQUE INDEX idx_audit_chain_seq ON audit_log(chain_seq) WHERE chain_seq IS NOT NULL;
-- The last row the retention purge deleted from the chain, which the chain verifies forward from.
CREATE TABLE audit_chain_checkpoint (
    id         INTEGER PRIMARY KEY CHECK (id = 1),
    seq        INTEGER NOT NULL,
    hash       TEXT    NOT NULL,
    created_at INTEGER NOT NULL
);
