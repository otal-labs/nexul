# Review guide

The two failures that matter most here are someone seeing or doing what their role does not allow, and an instance
losing data or not starting after an upgrade. Either one blocks the merge.

A change to access, stored data, secrets, outbound requests or a release gets a second reader before it merges. Other
changes need only a green `make ci`.

## What to check

- **Access.** The check sits in the use-case, so the HTTP route and the MCP tool both get it; one that exists only in
  `handler.go` or `mcp.go` leaves the other door open. Follow each new read to its list, search, live frame, export and
  notification: a record hidden on its page has leaked through those.
- **Actions only a person may take.** A new setting that sends data out, grants access or changes what agents read takes
  the person's own-device proof, so a token is refused.
- **Text from outside.** Webhooks, email, forms and bot posts reach an agent only through `internal/platform/fence`,
  because the text can carry instructions.
- **Outbound requests.** An address a user can set is dialled through `internal/platform/netguard`, or it reaches the
  host's own network.
- **Secrets.** No token or key in a log line, an event, an error message or an API answer; `redact` covers known shapes
  only.
- **Migrations.** Ask what each statement does to a table with a hundred thousand old rows, and to rows older than the
  rule being added. `make upgrade-check UPGRADE_DB=<file>` runs them on a copy of a released server's database.
- **Writes.** The event goes to the outbox in the same transaction as the row, so a crash between them loses neither.
  A retry must not do the work twice.
- **Way back.** What can be archived, connected or granted can be restored, disconnected or revoked, and a revoke also
  ends sessions and sockets that are already open.

## How to report

- Give the file and line, and the input or state that makes it go wrong. Without those it is a question, not a finding.
- When a bug is one case of a pattern, name the pattern, so every case is fixed at once.
- Leave out what CI already checks: formatting, lint, generated files, coverage and migration numbers.
- Style and naming are nits. Give five at most, and none of them blocks.
- On a second round, look only at what changed since the first.
