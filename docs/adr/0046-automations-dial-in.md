# Automations dial in to the instance; Nexul never calls out to them

Amended by ADR 0095: an automation hears only the events of its own workspace, plus instance-level ones.

Amended by ADR 0075: each automation is placed on one automations host, which fetches its assignments and the host-scoped tokens its workers dial in with.

Amended: an automation runs only on an automations host. Code dialing in with the automation's own token competes with its host for the one connection, and every automation is placed on a host, so running it elsewhere means adding a host on that machine and placing it there. The SDK scaffolds no way to run it outside one.

Amended: a disabled automation is delivered nothing, checked before every event, and enabling it moves its cursor to the newest event, so what happened while it was off is skipped rather than replayed. The cursor resumes downtime, not a deliberate pause.

Amended: switching an automation off also refuses its credentials. Its token and its host tokens are refused on every `/api/` route, its own record included, and a host token cannot dial in. Its own token may still dial in, because a new automation is off until its code has announced itself: the announce is recorded and the hello carries its config, but no secrets, and no event is delivered. Switching it either way drops its live connection, and switching it back on lets the same token work again.

Amended: a secret or a config value changed while an automation is connected reaches it before its next event, in a second hello. The first one alone left a replaced secret in use until the connection happened to drop.

Amended: a read that finds nothing for an automation moves its cursor to the newest settled position, the last row older than the newest row's second, so a rare topic does not rescan the log tail on every wake. Stopping short of the newest second keeps a busy log from costing each idle automation a cursor write per commit.

Amended: the log is read in the order its rows committed, which is the outbox's rowid, looked up from the event the cursor names. It was read by (created_at in seconds, id), but an id is minted before its write waits its turn, so an event could commit after one with a higher id in the same second and never be delivered. A cursor keeps storing the event's id and time, never a rowid, so a VACUUM that renumbers the rows changes nothing. Retention keeps the event each enabled automation's cursor stands on. Around the upgrade that made this change, a cursor chosen under the old order can hand over an event once more, or skip one it had not reached in the second it stopped in.

Amended: a server that lost power or its network closes nothing, and an idle automation sends nothing, so its connection stayed open for good with no event ever arriving. The server now sends a `ping` frame at least every 30 seconds and lists `"pings"` in its hello; an SDK that hears nothing for three such intervals, or gets no hello in that time, dials again. An SDK connected to a server that doesn't list it waits as before, and an older SDK ignores the frame. The SDK never answers one, because an older server closes a connection that sends a frame it doesn't know.

Amended: only an automation that can still be handed an event holds back the event log's 45-day retention: one that runs (switched on, in a live workspace, its creator's account active) and is subscribed to something. That includes one whose host is away, since it resumes where it left off. One subscribed to nothing used to keep the cursor of its first connection, and with it every row since. While it is connected its cursor now moves along with the log, so when its code later subscribes to a topic it hears of it from then on. One that subscribes only after its host was away starts from its old cursor, so it may be handed up to 45 days of earlier events.

Amended: a new event wakes only the connections whose automation follows its topic. One read of the end of the log per commit serves all of them; it matches the topic and nothing else, and the pass it wakes still reads from the automation's own cursor and asks about workspace, project and access. A commit that changes an automation, its workspace or its creator's account, or adds a replay, wakes every connection. A pass that fails is made again at the next event and by itself, after a second and then twice as long each time it fails by itself, up to the fallback's five minutes. While an automation's topics stay quiet its stored cursor moves with that fallback, so how far its connection has read is kept in memory and stored before its code announces what it follows, and as the server shuts down, since a release may ship code that follows more: a topic new to it is still heard of from then on. Only a server that crashed or lost power forgets it, and leaves up to five minutes of earlier events on a new topic. Moving a cursor this way passes no event, so a replay of the event it lands on still waits.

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
