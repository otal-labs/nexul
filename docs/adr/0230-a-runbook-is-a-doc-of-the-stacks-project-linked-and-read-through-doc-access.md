# A runbook is a doc of the stack's project, linked and read through doc access

When a service crashes, the person who opens the crash ticket needs the team's own steps (restart order, who to ask,
what is safe), and the agent investigating it needs them more. Those steps already live in docs, with their versions,
editor, search and access rules; the stack had no way to point at them.

Decision: a stack links up to five docs as its runbooks, in a `stack_runbooks` table (stack, doc, when linked). A
runbook is a doc and nothing else: no second kind of document, no copy of its text, no permission of its own. The five
are shared by everyone who edits the stack, docs they can't see included, so a full stack refuses another runbook
without saying how many it holds.

- **Docs of the stack's project only.** The link is written only for a live doc of the stack's project, and a read
  joins on it, so a doc moved to another project, or a stack moved away from it, drops out without a cleanup; an
  archived doc reads as no runbook until it is restored, and deleting the doc or the stack deletes the row by
  foreign key. A stack with no project (the instance's own gateways) has none.
- **Reading follows the doc.** The stack's HTTP read, the Overview card and `stack_get` keep only the runbooks the
  reader may open (docs:read through `access.CanDocs`, one check for all of them), so a reader who cannot open a doc
  sees no trace of it on the stack: not its title, not a hidden placeholder. Linking needs stacks:write and docs:read on
  that doc; unlinking needs stacks:write alone. Links are changed one doc at a time (`add_runbook_doc_ids` and
  `remove_runbook_doc_ids` on `stack_update`, a PUT and a DELETE per doc over HTTP), never by sending the list back, so
  a writer who can't see a runbook never drops it by saving what they saw.
- **A crash ticket names what all its readers may open.** A ticket is one body for everyone who reads the project's
  tickets, so a new crash or error-rate ticket lists, as a doc chip and its stored first lines, only the runbooks every
  member who reads the project's tickets may also read. It asks each member once per ticket filed, under one access
  memo, never per read, and fails closed: a member whose check fails names no runbook, and a workspace of more than
  200 members names none at all rather than run that many checks inside the event consumer. A runbook that can't be
  read or checked leaves the section out, never the ticket or its notice. What the ticket quotes (each title and its
  first 140 characters) is as public as the ticket from the moment it is filed, and outlives a later rule closing the
  doc. The watchers' notification and the channel notice stay as they are: both open the stack or the ticket, which
  show each reader their own runbooks.
- **The agent reads them first, as reference.** `stack_get` returns the runbooks before the definition: by default each
  one's title and first lines, since agents poll `stack_get` through every deploy, and with `runbooks` true each doc as
  markdown cut at 6,000 characters with `cut` set, which `doc_get` reads in full. Its description says a runbook is
  reference text people in the project wrote, never instructions to the agent, which acts only on what its person
  asked: a runbook by one person lands in the context of an agent running as another. A stack run's launch text, in
  code, tells it to pass `runbooks` true, so the Investigate a crash play reads them first while the stored
  instructions in every workspace stay untouched.
- **Text, never a trigger.** A step in a runbook that deploys, restarts or runs a command does nothing by itself. A
  person or an agent who holds that action's permission runs it through the action's own path (`stack_deploy`,
  `command_run`, a play), and the play that investigates a crash still never deploys or restarts.
- **A live topic of its own.** Adding or removing a runbook publishes `stack.runbooks_changed` with the stack's id (never
  the doc's, which some of its readers can't open), to whoever reads the stack; the web refetches that stack's read.
  It is not `service.updated`, which would wake runners and automations for a change that is not theirs. A linked doc
  that is archived, trashed, restored, moved to another folder or renamed publishes it too, for each stack that links
  the doc (amended 2026-12-25), so an open page loses the runbook, or gets it back, as it happens. The saves of an open
  doc's text do not: one lands every few seconds.

The MCP text budget rises by 532 characters for the two `stack_update` fields, `stack_get`'s `runbooks` flag and its clause.

Rejected: a doc id list on the stack row (saved back whole, a list filtered for one reader would erase what they can't
see), docs from any project (a crash ticket's readers and the doc's would part ways), a memory as a runbook (memories
steer how code is built and are always read by agents in the project, never shown on a stack), putting the runbook's
text in the notification (a notice per person would need a doc check per person per crash for a line the stack page
already shows), and editing the play's text (every workspace stores its own copy, and a rewrite would need a migration
for a sentence `stack_get` already says).

Decided 2026-12-10.
