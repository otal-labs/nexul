# A lesson from a failure is a memory proposal, and only a person accepts it

Agents repeat a mistake another run already found the fix for: the missing env var, the restart order, the command that
fails. Memories carry that knowledge forward, but only when someone writes one. Writing them automatically from a
failure is the obvious fix and the dangerous one: a memory steers every later agent turn in its project, so a memory
written by the server from a failure would let one confused run, one hostile log line, or one outsider's ticket text
instruct every agent that comes after.

Nexul records failures in several places: an outage in `service_outages`, an error-rate episode in
`error_rate_episodes`, an error group, a failed test or check on a ticket. What they share is a ticket: a crash ticket,
an error-rate or error group ticket, the ticket a result was reported on. The Investigate a crash play always writes
what it found to a ticket, so the ticket is the failure a lesson comes from, and one rule (one proposal per ticket)
covers every kind.

Decision: a lesson is a **memory proposal**, a row in `memory_proposals` apart from `memories`, which becomes a memory
only when a person accepts it.

- **Inert until accepted.** A proposal lives in its own table, so nothing that reads memories (the turn's named
  memories, `memory_list`, search, the version history) can see one by accident. Accept creates an ordinary memory and
  marks the proposal accepted in one transaction; a second accept, or one after expiry, changes no row and is refused.
- **Accept needs the web app, signed in as yourself.** Accept is refused through MCP and on anything but a person's own
  device session: a personal access token (which a run on its person's computer holds, with the full toolset), a
  narrowed run token, an automation token, an agent's sign-in grant and viewing as someone, the rule exports use for
  downloads. This is the one memory action an agent does not get, on purpose: the person in the loop is the feature. Dismiss is the browser's too; an agent has no reason to clear a person's queue.
  Proposing, listing, accepting and dismissing need `memories:write` in the project, the same bit that writes a memory,
  so proposing never lets anyone do more than they already could.
- **What a person sees is all there is.** A proposal's title (at most 120 characters), when-to-use line and lesson, and a
  person's edits at accept, refuse any Unicode format character (category Cf: tag characters, bidirectional controls,
  zero-width characters, the byte-order mark), which a browser draws as nothing while a model reads it. Evidence is
  shown, not saved, so it keeps them, and the card writes each one out as a visible `\u{…}` escape. The card says the
  lesson and the evidence may come from text someone outside the team wrote.
- **Evidence is quoted, never pasted.** A proposal carries the lesson's title, when-to-use line and text (at most 2,000
  characters, in the proposer's own words) and, apart from them, `evidence`: the log lines, errors or review text it
  rests on (at most 4,000). The page shows the evidence read-only beside the editable lesson; accepting copies only the
  lesson. The server never moves text from a log, ticket or review into a memory body.
- **Never always included.** Accept saves the memory with Always included off, whatever was proposed; `memory_create`
  refuses `always_included`, a `kind` or a clone together with a proposal. A person switches it on afterwards if every
  turn should read it.
- **Bounded.** One proposal per ticket, ever (a unique ticket id), so a crash loop or a dismissed lesson is not
  proposed again. At most five open per project, counted in the same transaction as the insert, so a run that keeps
  failing cannot flood the people who decide. An open proposal expires 14 days after it was made: it leaves the list,
  frees its place under the cap, and can no longer be accepted. The ticket must be one of the project's that the
  proposer can read, and deleting it deletes its proposal.
- **Who proposes.** The Investigate a crash play's instructions end with a lesson step: when the cause is a fact a later
  run would need and no memory says it yet, propose one with `memory_create`'s `proposed_from_ticket` and `evidence`
  (one tool, extended, no new one). The step rides on the run someone already switched on: it starts no run, spends no
  turns of its own, and the seeded auto play still ships off. The play keeps the full toolset, since no narrowed
  toolset serves `stack_get` and the logs it needs; the guard is the accept, not the toolset. Migration 0210 gives the
  step to every workspace whose copy still holds the previous default; an edited copy keeps its own text.
- **Told, not shown everywhere.** `memory.proposed` fans out an inbox item to the workspace's members who may write
  memories in the project; it opens the project's open proposals with Accept and Dismiss. The Memories list says how
  many wait to the same people. `memory.proposed`, `memory_proposal.accepted` and `memory_proposal.dismissed` carry the
  ids, project and title, never the lesson or the evidence, and push live only to the project's memory writers.

What this does not stop: a run with the full toolset and `memories:write` can still call plain `memory_create` or
`memory_update`, always included too, as it could before. The proposal flow steers an honest run toward a person's
accept; it is not a control against a hostile log line read by such a run. Refusing plain memory writes to narrowed runs
whose play has not opted in is NEXUL-270, which amends ADR 0228.

The MCP text budget rises by 231 characters for the two `memory_create` fields, after cutting a sentence the `kind`
field already said.

Rejected: a draft state on `memories` (every reader of memories would need to learn to skip it, and one that forgot
would hand a draft to agents), letting a run accept with a narrower toolset (the run proposing and the run accepting
would be the same agent), writing the lesson from the evidence on the server (the evidence is untrusted text), scoping
lessons to a stack or a service (a memory belongs to one project; the when-to-use line names the stack), and a
separate "lessons" play run after a ticket closes (it would spend a run per failure for what the investigation already
knows).

Later: drafting an edit to an existing memory when runs fail on the same fact, review dates on memories, and showing on
a memory the failure it came from.

Decided 2026-12-10.
