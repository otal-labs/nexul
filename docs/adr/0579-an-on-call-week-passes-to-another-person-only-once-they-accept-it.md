# An on-call week passes to another person only once they accept it

A rotation gives the holders of a role a week each (ADR 0390). Someone the week didn't suit could only ask whoever put the
role on call, who could change nothing but the role itself.

Decision: whoever has a week may ask another person on the rotation to take it. It stays theirs, and they are paged, until
that person accepts. Nobody can drop a week, so there is always somebody on call.

- **One row a week.** `on_call_handovers` holds, for a project's week, who took it, who gave it away, and who is being asked.
  A usual turn has no row and is still worked out. One row means one open request a week, so two requests at once can't both be
  accepted, and a week that was taken is handed on the same way. Every write names what it read, and changes nothing if that
  has moved since.
- **Whoever took a week is checked when it is used.** They have it only while they hold the role and can open the stacks.
  Otherwise the usual turn is paged at once, without waiting for an event. For a stack they alone can't open, only that
  stack's page goes to the usual turn.
- **A change in who holds the role settles the rows.** It gives back a week whose taker is off the rotation, for good, and
  tells whoever has it now. Weeks aren't stored, so someone joining moves the turns: a request about a week that is no longer
  the asker's ends, and both hear it. A week somebody accepted stays theirs, since they agreed to those days.
- **A request ends when its week starts.** One made while the week runs ends with the week. The loop that sends pages also
  ends requests, as it already sleeps until the next thing is due, and it deletes weeks that are over.
- **Another role on call drops the rows** in the same write. The old role's people are not told, as they are not when the
  rotation is turned off.
- **A person's own act.** Asking, answering and withdrawing take the person's own device and `stacks:read`. An agent could
  otherwise move the duty to answer at night to somebody. `project_get` shows agents the weeks that are handed over.
- **Reachable for a role that only takes turns.** Such a role can't open the project's settings, so the list of weeks is in
  the on-call notice too. On the phone the notice opens the same list.
- **A notice per week.** An unread notice is replaced by the next about the same thing, so each notice is about one week. News of
  another week never hides that this one is yours again.
- **Pages only.** Tickets of a stack the role owns (ADR 0355) keep to the usual turns: a project's rotation is one of several
  things a role's rota serves.

Rejected: a plain decline, which leaves a week nobody answers for; storing every week, which would need rewriting whenever the
role changes; and letting whoever set the rotation move weeks between others, which skips the consent this is about.

Left out: swapping two weeks in one step, holidays, and turns of another length.

Decided 2026-12-22.
