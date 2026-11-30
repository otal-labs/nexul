# ticket_list reads whose move it is as next_move

The workspace home lists the open tickets waiting on the viewer through `GET /api/tickets?waiting_on=`. Agents had no
way to ask the same question: `ticket_list` filters by developer, but a ticket in testing is the tester's move, not the
developer's, so "what is waiting on me" took a list per stage and a merge.

Decision:

- **`ticket_list` takes `next_move`**, a login or `me`, and keeps the open tickets whose next move is that person's: the
  tester's while the ticket is testing, else the developer's, work in motion first. It runs through the same
  `TicketFilter.WaitingOn` and SQL page as the home's list, so access, paging and order are the home's.
- **It is not called `waiting_on` on the tool.** `ticket_list`'s results already carry `waiting_on`, the keys of the
  blockers a ticket still waits on. One name meaning a person on the way in and tickets on the way out would make an
  agent pass blocker keys as the filter. The HTTP gateway keeps `waiting_on`, where no result field shares the name.
- **No budget raise.** The field and its description add 188 characters to `tools/list`, which stays under
  `advertisedBudget` (ADR 0171).

The trade-off: the gateway and the tool name one filter two ways. `TestTicketRows_ShowWhatTheRowByRowCheckShowed`
holds both to the same rows for every viewer.
