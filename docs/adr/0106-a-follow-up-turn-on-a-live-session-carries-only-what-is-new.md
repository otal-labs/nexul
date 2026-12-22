# A follow-up turn on a live session carries only what is new

Amended by ADR 0111: the full prompt names the ticket or doc and the memories instead of carrying them, system
messages are left out of every prompt, and a play run's start on a live session sends its play part without the
Intro and Footer.

Amended by ADR 0114: on T3 Code's protocol 2, a thread T3 imported from protocol 1 gets the full prompt until one of
its runs completes, because T3 hands it only an excerpt of its old history, and a turn that moves a thread to another
provider instance gets it too, because T3 hands the new provider only a summary.

Supersedes ADR 0065 in part: the interview memory and the other always-included memories reach every session in
full, not every turn.

An `@Agent` mention that starts a harness session sends the full prompt: the instructions, the memories index, the
always-included memories, the ticket or doc, the conversation so far, and the images those bodies embed. A later
mention in the same conversation runs on the same session, which already holds all of that, so it sends only the
messages posted since the last prompt, without the Agent's own replies, and the request. The full prompt goes again
only when the harness creates a session, because the conversation has none yet or the stored one is gone.

The owner saw every follow-up in a ticket thread repeat the memories, and a mention made while the previous turn was
still running repeat that turn's messages too. The always-included memories were deliberately re-sent on every turn
under ADR 0065, so a cheap model would not lose the rules; within one session the rules are already in its context,
and repeating them costs a large prompt per message for nothing the model did not have.

How far a conversation has been sent is its cursor: the time of the newest message the last prompt was built from, and
that prompt's last message in the order they were stored, kept as a receipt in `processed_events` that no retention pass
deletes. A message is new when it is later than the first, or stored after the second and at most a day older than the first. The time alone lost messages: it is
kept to the second, so one landing in the same second just after the prompt was built was never sent. Message ids can't
replace it, since a notice, a mailed reply and a relayed message have ids made from a key, not from the time. A
conversation without a receipt yet goes by the time alone, as an older release does. The cursor moves when the harness
accepts the prompt, not when the turn ends, so messages posted during a turn are not skipped and a mention mid-turn does
not repeat them. A fresh session after a lost one still gets only the messages after the
cursor, including the Agent's replies it never saw; it does not get the conversation's older history back.

Rejected: re-sending the always-included memories on every turn of a long session in case the model drifts. If that
shows up in practice, the answer is a fresh session, not a heavier follow-up.

Decided 2026-10-02.
