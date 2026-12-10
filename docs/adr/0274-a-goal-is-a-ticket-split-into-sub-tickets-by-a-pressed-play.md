# A goal is a ticket, split into sub-tickets by a pressed play

A big goal needs many tickets and many runs. A person writes the plan, files the tickets, wires their order and starts
a play on each; splitting and dispatching are the slow parts. Sub-tickets (ADR 0231), blockers, priority and claims with
a lease now hold everything a plan needs, so a lead agent's plan can be written into what exists.

Decision: every workspace gets a built-in ticket play, **Split with AI** (`split-with-ai`), shown on a ticket in a
backlog column. Pressed on a goal ticket, a run reads the goal, its doc and thread and its existing sub-tickets, and
files the missing pieces as sub-tickets under the goal, each with acceptance criteria, a suggested priority and blockers
between them where one cannot start before another lands. They land in the project's first column with nobody
assigned. A person reviews them on the board and starts each the usual way.

This is the planning half of the feature. The rest of its first version is not built:

- **No run starts on a sub-ticket.** Queuing a play per sub-ticket in blocked-by order would let one press fan out into
  many runs, on several people's computers and agent tokens, none of whom pressed. Each sub-ticket starts when someone
  moves it to In progress or presses a play on it, as today; claims with a lease (ticket_list `ready`) already let
  agents take the next unblocked one.
- **No goal view with run state.** The goal's **Sub-tickets · N of M done** section lists each piece with its column,
  and the board card shows the count; a per-piece run state is later.

Choices:

- **A goal is a ticket, not a doc or a new object.** A ticket already has children, a done count, blockers, a thread and
  plays; a doc has none of them. To tickets via AI stays as it is for docs: changing a built-in's text means rewriting
  existing copies, which an upgrade never does.
- **The server bounds the split.** A run held to a narrowed toolset may leave at most 20 sub-tickets under one ticket,
  counting those already there, whether it files them or attaches existing ones; a person is not capped. The count is
  read inside the write transaction, so parallel calls cannot pass it together, and `ticket_create` refuses a narrowed
  run's whole batch up front when it would. The parent's
  project already binds the children. The instructions read the existing sub-tickets first and file only what is
  missing, so a rerun adds rather than duplicates, and the cap stops a run that ignores them.
- **Agent-filed and quiet.** The pieces are filed through `ticket_create`, so their reporter reads "Nexul on behalf of"
  the presser like every ticket an agent files, and nothing a narrowed run writes starts an auto play (ADR 0250), so a
  piece the run moved or assigned against its instructions still starts nothing.
- **Fenced and narrowed.** The goal may be a synced issue a stranger wrote. The run gets its title and body inside the
  per-prompt nonce fence (ADR 0250) as text to split, capped at 8,000 characters, and its instructions name the goal,
  its doc, thread and existing sub-tickets as data. The play is seeded narrowed to **Tickets and docs**, even under
  instance instructions an admin rewrote.
- **Pressed only.** It has no auto play, so it spends nobody's agent until someone presses it.
- **Existing workspaces get it by migration**, under the next free label, as Triage and Plan tests did; an upgrade
  never changes an existing play's toolset or text.

The cap covers sub-tickets only. A run talked round by a goal's text can still file top-level tickets without limit (100
per `ticket_create` call, any number of calls); they start no auto play and notify nobody unless assigned or mentioned.
Capping what one narrowed run files in all is its own ticket.

What Tickets and docs still allows, which only the instructions forbid: changing the goal or any ticket's status,
developer, tester or project, setting blockers on tickets outside the goal, deleting tickets, doc and memory writes,
attachments, recording a test result, and posting to any conversation it can see.

Rejected: extending To tickets via AI to queue runs (it starts work nobody pressed for); a goal object of its own (a
ticket with sub-tickets already is one); and a cap only in the instructions, which a talked-round agent can ignore.

Decided 2026-12-10.
