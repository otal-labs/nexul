# Alerts wait ten minutes at most when the server itself may be unable to reach its hostnames

Builds on ADR 0240.

When the server's own way out failed, every uptime check read "could not be reached" together, and each opened its own
episode, crash ticket and channel notice within three minutes, none of them about the stack they named.

Decision: every result is recorded as it is, and a check that failed often enough because nothing answered opens its
episode only after one look at all of them. When that look says the server is the likely cause, the episodes are held back, for ten minutes
at most, and the instance Owners are told once.

- **What it takes.** The newest result of every enabled uptime check, not of one pass, since checks run at different
  intervals and seconds. More than half of the distinct hostnames, at least three, on at least two stacks, do not answer.
  One path that answers is the hostname answering, and checks in an open episode are left out: their outage is known.
- **The machines are the evidence.** A hostname counts only while a runner on its stack's machine is connected. The runner
  dials in, so a connected one says that the machine is up and that the server's way out is what differs. A machine whose runner is gone
  explains its own hostnames, which are told at once. Every machine gone at the same moment, two or more, is the server
  cut off from all of them and counts too; one machine behind every stack is not.
- **Ten minutes, whatever the count says.** The evidence is good and not certain: a proxy that died on a machine that is up
  looks the same. So a hold ends when most hostnames answer again, or after ten minutes, and the loop wakes for that.
  Then every held episode opens, dated from the failure that was enough for one. No outage is told later than ten minutes after it would
  have been.
- **Once a stretch.** `stack_check_pause` keeps the stretch until most hostnames answer again, so what still does not
  answer after its ten minutes holds nothing back a second time, and neither does what joins it. The row outlives a
  restart, and for the first minute after one nothing is decided, since the runners are still connecting. With no uptime check left there is nothing unreachable, so it goes.
- **A hold that ends early asks again.** A held check failed while nothing could be reached, so when the others answer it is
  probed at once, not believed and not left to its next time, which may be an hour away.
- **Who hears.** The instance Owners, since nobody who watches one stack can fix the server's network. `paused_since` on a
  stack's checks (`checks_paused_since` on `stack_get`) tells its readers that alerts are on hold.
- **A `down` answer waits for nothing**, since the server reached the site, and neither does a heartbeat, which comes in.

The limits: a real outage that leaves the machines connected, such as the shared proxy failing, is told up to ten minutes
late, with the Owners' notice in its place meanwhile. And checks probed rarely still hold an old "up", which can hide the
majority; their episodes then open as before.

Rejected: judging each pass by itself and recording nothing from a held one, which was built first and paused and resumed in turn as checks of different
intervals fell in and out of a pass, hid three paths of one dead hostname, and had no end; probing an address of our own choosing to
tell the two apart (an outside service every instance would call); and grouping by network path (out of scope).

Decided 2026-12-22.
