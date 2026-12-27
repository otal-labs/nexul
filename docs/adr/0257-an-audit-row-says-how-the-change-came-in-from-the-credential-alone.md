# An audit row says how the change came in, from the credential alone

An audit row named the person behind a change and nothing else (ADR 0138): a change from the browser, from a script's
token, from the agent on a paired computer and from a play run all read the same. After an incident the team pieced
together which run on which computer from the trail list, the token list and ticket history.

Decision: every new audit row records `via`, how the change came in, read from the credential that authenticated the
request and from nothing the caller says.

- **One place decides.** `auth.ViaFromCtx` names the credential `RequireAuth` resolved: `session` (a device session,
  browser or phone), `run` (a run's own token, with the computer it was minted for and its play run), `computer` (a
  paired computer's token, with the computer), `grant` (an MCP client's sign-in grant), `token` (any other personal
  token) or `setup` (the first-run pass). The composition root's audit resolver adds `automation` and `integration` for
  their gateways, and a bot's post is `webhook`. Both adapters write through that resolver, so no call site sets a field.
- **The run comes from the token.** A run that gets a token of its own (on someone else's computer, held to a narrowed
  toolset, or set off by a call held to ask-first tools, ADR 0210, 0228, 0236) records the computer and, for a play
  run, its trail id on the token when it is minted (`personal_access_tokens.run_computer_id`, `run_trail_id`). The play
  runner marks the run's context once (`identity.WithTrail`), beside its held-to list, and the token minting reads it.
  A chat turn's own token records the computer and no trail.
- **What is not recorded.** A play run with every tool on its starter's own computer reaches Nexul with that computer's
  token, so its rows say `computer` and the computer, not the run: the token cannot tell the run from the person's own
  agent there. Rejected: a header the computer app adds, which anyone holding the computer's token could set to any run;
  and guessing the run from what is running on the computer, which the audit log would then state as fact. Giving every
  play run a token of its own closes this, at the cost of a separate provider instance per run on every computer, and
  is left for when someone asks.
- **Nothing secret.** The row holds the kind and two ids. A computer id and a trail id open nothing; the token, its id
  and its prefix stay out.
- **Old rows are not rewritten.** Migration 0225 adds `via`, `via_computer_id` and `via_trail_id` as nullable columns.
  A row from before reads with no `via`, which means not recorded, never a session.
- **Core, carried by the stream.** What a row records is core, read at `GET /api/audit`, which only grows: the three
  fields appear on rows that have them. The enterprise stream (ADR 0190) sends the row, so its body gains the same three
  fields, always present and empty when not recorded. Its body has no version: fields are only ever added, never renamed
  or removed, and a receiver ignores what it does not know.

Left for later, as the feature doc says: the model, filters by run or computer, and a link from a run to its rows. The
audit log has no screen of its own, so there is no column to add; the run is found with `trail_list` by its id.

Amended 2026-12-27 (ADR 0606): a Claude play run with every tool on its starter's own computer now has a token of its own, so its
rows say `run`. A run on another agent there still says `computer`.

Decided 2026-12-10.
