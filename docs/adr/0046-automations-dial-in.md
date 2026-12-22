# Automations dial in to the instance; Nexul never calls out to them

Amended by ADR 0095: an automation hears only the events of its own workspace, plus instance-level ones.

Amended by ADR 0075: each automation is placed on one automations host, which fetches its assignments and the host-scoped tokens its workers dial in with.

Amended: an automation runs only on an automations host. Code dialing in with the automation's own token competes with its host for the one connection, and every automation is placed on a host, so running it elsewhere means adding a host on that machine and placing it there. The SDK scaffolds no way to run it outside one.

Amended: a disabled automation is delivered nothing, checked before every event, and enabling it moves its cursor to the newest event, so what happened while it was off is skipped rather than replayed. The cursor resumes downtime, not a deliberate pause.

Amended: switching an automation off also refuses its credentials. Its token and its host tokens are refused on every `/api/` route, its own record included, and a host token cannot dial in. Its own token may still dial in, because a new automation is off until its code has announced itself: the announce is recorded and the hello carries its config, but no secrets, and no event is delivered. Switching it either way drops its live connection, and switching it back on lets the same token work again.

Amended: a read that finds nothing for an automation moves its cursor to the newest settled position, the last row older than the newest row's second, so a rare topic does not rescan the log tail on every wake. A row in the newest second stays past the cursor, because a later commit may still land there with a lower id.

Amended: a server that lost power or its network closes nothing, and an idle automation sends nothing, so its connection stayed open for good with no event ever arriving. The server now sends a `ping` frame at least every 30 seconds and lists `"pings"` in its hello; an SDK that hears nothing for three such intervals, or gets no hello in that time, dials again. An SDK connected to a server that doesn't list it waits as before, and an older SDK ignores the frame. The SDK never answers one, because an older server closes a connection that sends a frame it doesn't know.

An automation opens one outbound WebSocket to the instance, authenticated by
its own scoped token, announces the subscriptions declared in its code, and
receives events down that connection; run reports ride back up it. It is the
Runner's pattern, for the same reason: first-party code has to work
identically in the bundled automations host, on an owner's server, and on a
laptop behind NAT — none of which can host a reachable inbound URL.

The trade-off against the webhook path the same product already had: no
inbound endpoint, no signature to verify, and a per-automation cursor into the
event log so a reconnect resumes exactly where it left off instead of losing
whatever arrived during downtime. In exchange the platform carries connection
state, and delivery is strictly sequential per automation. Signed webhooks
remain what they were, the delivery path for third-party integrations — two
delivery paths over one event log.

Decided: 2026-08-27.
