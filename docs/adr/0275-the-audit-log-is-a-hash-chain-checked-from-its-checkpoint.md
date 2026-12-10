# The audit log is a hash chain, checked from its checkpoint

Anyone who could write to the database could edit or delete an audit row and nothing would show. Teams whose agents
act with real permissions want evidence that the record is complete and unchanged.

Decision: each audit row written from now on is a link in a SHA-256 hash chain, extended in the write that inserts it,
and the chain can be checked in Nexul or offline from an export.

- **What is hashed.** Version 1 of a fixed byte encoding: the tag `nexul-audit-chain/1\n`, the row's place on the chain
  (`chain_seq`, 8 bytes big-endian), the previous row's hash (32 bytes), then every column as stored, in a fixed order
  (`id`, `actor_type`, `actor_id`, `token_id`, `action`, `created_at` as 8 bytes, `computer_id`, `computer_owner_id`,
  `job_id`, `via`, `via_computer_id`, `via_trail_id`). Each text field is `0` for NULL, or `1`, its length as 4 bytes
  and its UTF-8 bytes, so NULL and empty differ and no two field lists encode alike. A row records the version that
  hashed it (`chain_version`); a column added later goes into a new version, so an old row's hash never changes. A
  golden vector pins version 1, and the shipped Python verifier is checked against the Go code in a test.
- **Where it is extended.** In `appendAudit`, the one place both adapters and bot posts write a row, inside the same
  transaction, under the single writer: it reads the chain's head (one indexed statement over a partial unique index on
  `chain_seq`) and inserts after it. The unique index makes a second writer that read the same head fail instead of
  forking the chain. A statement-count guard pins the cost at one read per write. If the head cannot be read or its
  hash is damaged, the row is still written, off the chain, with an error in the log: a hand-edited cell must never
  silence the audit log or fail a bot's post. The check then names the damaged row.
- **Old rows are not rewritten.** Migration 0240 adds nullable `chain_seq`, `chain_hash` and `chain_version`. The chain
  starts at the first row written after the upgrade, from a genesis hash of zeros; earlier rows stay unchained and the
  check counts them.
- **Computer activity stays out.** Rows about actions on people's computers are a separate record read with Read
  computer activity, so they are not chained and not exported.
- **Pruning is not tampering.** Retention deletes the chain from its start, in order, stopping at the first row newer
  than the cutoff (a row whose clock ran behind waits for the one before it), and keeps the last deleted row's place,
  hash and time as the checkpoint (`audit_chain_checkpoint`). The chain verifies forward from there.
- **Checking it.** `GET /api/audit/verify` (Read audit log) checks at most 1,000 rows a call from the checkpoint, or
  from `after`, and names the first row that does not follow: `changed` (it, or the row before it, was edited),
  `missing` (rows before it are gone), or `unknown_version`. It returns the head and `next` to continue. Each call
  reads the checkpoint, its page and the count in one read transaction, which never blocks writers, so a purge
  committing meanwhile cannot read as a gap; a purge past `after` since the last call restarts the walk at the
  checkpoint. `GET /api/audit/proof` returns a zip with every chained row, read in one snapshot, and `verify.py`
  (Python 3 standard library), which recomputes the chain offline and with `--expect SEQ:HASH` checks that a head copied
  out earlier is still on it. The download's write deadline moves on with each write, so a stalled client releases the
  snapshot within 30 seconds and does not hold back the WAL checkpoint. Settings → Instance has an **Audit hash chain**
  card with **Check chain** and **Export proof**, shown on Read audit log alone, apart from the audit settings.
- **A hash, not a signature.** A signing key kept by the same instance is readable by whoever can read the database, so
  it adds nothing against the attacker a chain is for. The limit is stated plainly in the guide: the chain shows edits
  by someone who cannot recompute it, for example a change made by hand to one row. Someone with full write access to
  the file can rewrite every hash from the change on, or delete rows from the end, or move the checkpoint, and a purge
  by an Owner looks the same as that. What catches it is a copy outside the instance: a head copied out and checked
  later with `--expect`, or the enterprise stream, whose body gains `chain_seq` and `chain_hash` (fields only added, ADR
  0190), so a receiver holds every hash. Nothing new leaves the instance.
- **Not in this version**, as the feature doc says: signed checkpoints and anchoring them outside, chaining trails,
  longer retention. No MCP tool: the doc names none, and the audit log is read over HTTP today.

Decided 2026-12-10.
