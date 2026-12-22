# A role that owns a stack hands its tickets round weekly

ADR 0276 left a role as a stack's owner out: a ticket has one developer, so a role needs a rota to pick a person, and
on-call rotations, which would bring one, are not built.

Decision: a stack's owner, or an owner rule's, can be a role of the project's workspace. Its **rota is derived, never
stored**: the people who hold the role and may open the project, in the order their accounts were made, take a week
each, and the turn passes on Monday at 00:00 UTC. The ticket's reason names the role and says whose week it is. With
nobody on the rota the next owner in ADR 0276's order is asked, and with none left the ticket is filed unassigned and
says why.

- **Who is on it is who holds the role.** Nothing new to edit or keep in step, and nobody can be put on a rota who
  doesn't hold the role. A role may hold no permissions, so a team that only takes turns is a role with none.
- **Someone joining or leaving can move whose week it is**, since the turn is the week's number over the rota's length.
  Accepted: on-call rotations with their own dates, swaps and overrides replace this when they come.
- **A CODEOWNERS team maps through a Team rule**, `@acme/web` to a role or a member, written by whoever may change the
  stack. It never maps by a name that looks the same, for ADR 0276's reason.
- **No new permission.** `stacks:write` picks a role as it picks a person, and a role grants nothing by owning a stack.
  Whoever reads the stack sees the role's name, which every member already reads, and who has this week, not the
  rota's other people. A role of another workspace is refused without being named.
- **Stored** as `stack_ownership.owner_role_id` (migration 0315) and `role_id` and `team` in the rules' JSON. A role
  deleted later leaves its id behind: the settings say it no longer exists, tickets pass it over, and the scorecard's
  owner rule fails.
- **Only a newly named owner is checked.** A person who left or a role that was deleted stays where the ownership
  already names it, since the settings save the whole ownership for each change and two dead owners would lock it.
- **A client that sends no `owner_role`** keeps the stack's role unless it names a person, so a page opened before the
  upgrade clears nothing.

Rejected: an ordered list of people with dates per role or per stack (an on-call schedule, which is its own feature),
and the holder with the fewest open tickets (nobody could say ahead of time whose turn it is).

Decided 2026-12-22.
