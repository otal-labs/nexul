# A lesson from a failure is a memory proposal, and only a person accepts it

Agents repeat a mistake another run already found the fix for: the missing env var, the restart order, the command that
fails. Memories carry that knowledge forward, but only when someone writes one. Writing them automatically from a
failure is the obvious fix and the dangerous one: a memory steers every later agent turn in its project, so a memory
written by the server from a failure would let one confused run, one hostile log line, or one outsider's ticket text
instruct every agent that comes after.

There is no incident or episode record to hang lessons on. The failures Nexul records all end in a ticket: a crash
ticket for an outage, an error-rate episode's ticket, an error group's ticket, a failed test or check reported on a
ticket. So the ticket is the failure a lesson comes from.

Decision: a lesson is a **memory proposal**, a row in `memory_proposals` apart from `memories`, which becomes a memory
only when a person accepts it.

- **Inert until accepted.** A proposal lives in its own table, so nothing that reads memories (the turn's named
  memories, `memory_list`, search, the version history) can see one by accident. Accept creates an ordinary memory and
  marks the proposal accepted in one transaction; a second accept, or one after expiry, changes no row and is refused.
- **Only a person accepts.** Accept is refused through MCP, on a play run's narrowed token, and on an automation token,
  so no agent run accepts its own lesson. This is the one memory action an agent does not get, on purpose: the
  person in the loop is the feature. Dismiss is the browser's too; an agent has no reason to clear a person's queue.
  Proposing, listing, accepting and dismissing need `memories:write` in the project, the same bit that writes a memory,
  so proposing never lets anyone do more than they already could.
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
  toolset serves `stack_get` and the logs it needs; the guard is the accept, not the toolset. Migration 0208 gives the
  step to every workspace whose copy still holds the previous default; an edited copy keeps its own text.
- **Told, not shown everywhere.** `memory.proposed` fans out an inbox item to the workspace's members who may write
  memories in the project; it opens the project's open proposals with Accept and Dismiss. The Memories list says how
  many wait to the same people. `memory.proposed`, `memory_proposal.accepted` and `memory_proposal.dismissed` carry the
  ids, project and title, never the lesson or the evidence, and push live only to the project's memory writers.

The MCP text budget rises by 228 characters for the two `memory_create` fields, after cutting a sentence the `kind`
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
