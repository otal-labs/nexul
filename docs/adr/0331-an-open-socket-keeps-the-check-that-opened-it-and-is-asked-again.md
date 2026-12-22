# An open socket keeps the check that opened it and is asked again

Amends ADR 0304.

A request is checked every time; a socket was checked once, when it opened. The live feed re-checked its frames, and a
revoked session or token ended its sockets, but nothing else did: someone taken off a doc kept reading and writing it in
the editor they had open, a log tail kept streaming, and a terminal on a machine kept taking commands, for as long as the
tab stayed open.

Decision: `internal/platform/opensocket` is the one way a person's socket opens. `RequireWS` holds the request with its
sign-in; `opensocket.Accept` upgrades it with the check that admits its person, and keeps that check.

- **What asks again.** A commit that changes an account, a session or a token asks which sign-ins are still good, in one
  statement for every socket. A commit that changes a membership, a role, a rule or a workspace asks each socket's own
  check once, all of them sharing one access memo. A doc or folder moved, or a ticket or a stack moved to another
  project, asks too: their tables are written by every save, so the move says it, not the commit. Any other commit asks
  nothing.
- **When it takes effect.** A socket carries no message in either direction while such a commit is unasked, so what
  someone loses on their next request they lose on their next message. A loop asks as well, which ends a socket that
  carries nothing. A session or token that simply runs out ends its sockets at that moment, by a timer.
- **While it opens.** The socket is held first and asked second, so a sign-out or a revoke that commits in between is
  not missed.
- **A check that cannot answer twice in a row ends the socket.** One failed read ends nothing. A client reconnects and is checked again, and an editor resends what the
  server lacks.
- **Commands on a machine** stop with their terminal: whoever loses Run commands there, or whose account closes, loses
  the ones still running, as someone a computer was shared with already did. A check that cannot be read stops none of
  them and is made again after a few seconds.

`Accept` refuses a request nothing holds, and `boundaries/sockets_test.go` fails when anything else upgrades one. A
program's socket (a runner's, its streams, an automation's) opens with that program's own credential and ends when the
credential does; the test lists each with what ends it, and any reverse proxy that carries an upgrade through.

Someone who may still read a doc but no longer edit it has their editing socket closed; the page then shows the doc
to read.

Rejected: an event handler per kind of socket, as computers have, since each new socket would have to remember one; and
asking on a timer, which leaves a window and costs reads while nothing changes.

Decided 2026-12-22.
