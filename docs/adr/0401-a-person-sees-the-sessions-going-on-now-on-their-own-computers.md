# A person sees the sessions going on now on their own computers

Someone with several paired computers could not see in one place which agent sessions were going on, or which one waited
for them, and a session started in T3 Code itself showed nowhere. Nexul already holds a connection to each of a person's
computers while they have it open, and T3 Code reports every thread's change on it (ADR 0127).

Decision: **Live sessions**, a page in Computers, `GET /api/pairing/sessions`, and `sessions` on `computer_list` with a
computer's id.

- **Kept in memory, from the connection already held.** The sessions working, waiting for an answer, or with background
  work left running, whoever started them. A connection that drops forgets them, since the next one reports every thread
  again; meanwhile the computer reads as not connected, never as idle. No table, no poll.
- **`computer.sessions_changed`** tells the owner's open pages to read the list again. It names the computer and nothing of
  the session, and only when a listed session began, ended or changed.
- **Its owner's alone**, until they show them to their team (ADR 0485). A session's title says what somebody works on, so nobody the computer is shared with, no
  teammate and no admin reads the list.
- **Never a session someone else started there, nor one it opened.** A run on a shared computer (ADR 0210) may be about a
  ticket the computer's owner cannot open. Such a run, and a narrowed run of one's own, uses a provider instance made for
  it, which T3 Code names on the thread. A thread that run delegates to or forks may take any instance, so each thread is
  judged by the root of its line, which T3 Code names too: when that is on such an instance, the session is listed only if
  a run on record says the owner started it. One whose root is not known, or not yet recorded, is left out rather than
  named. "Runs by others" still says who ran which play.
- **Nor a thread an agent opened by itself, on a computer that is shared.** It is the root of its own line, and nothing on
  it says whose agent that was. On a computer shared with nobody it is listed.
- **A subagent is not a session.** Its work is part of the session that delegated it.
- **An agent may ask while no page is open.** Then no connection is held, so `computer_list` with an id reads the
  computer's threads once and hangs up.

Not here: messaging or stopping a session from the list, links to its run or ticket, and a hint that two share a branch.
Teammates' sessions came after, by a switch of their owner's (ADR 0485).

Rejected: storing sessions (stale the moment a computer drops), and a permission to read others' (nothing asks for it yet).

Decided 2026-12-22.
