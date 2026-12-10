# A workspace's chosen events post to notification destinations through a queue of their own

Nobody watches a browser tab. A failed deploy, a service that goes down, an error-rate trip or a play waiting on an
answer reached a person only as an inbox notice and a phone push. Teams that live in Slack or Discord had to build an
automation that calls a webhook to hear about them there.

Decision: a workspace keeps notification destinations, each a Slack or Discord incoming webhook URL or a signed webhook,
with the events it gets (any of deploy failed, service down, error-rate trip, play waiting on an answer) and at most one
project. Each message is the line the inbox already words (the stack, service or play name) and a link to the page,
nothing else from the event. Slack gets `{text}`, Discord `{content}` with mentions switched off, and a webhook a JSON
body with `event_id`, `event`, `title`, `url`, the subject and `sent_at`, signed as `X-Nexul-Signature` with the
destination's secret (`webhooksig`, as ADR 0043 and ADR 0190 sign theirs).

- **The bus only queues.** A subscriber of `deploy.updated` (status failed), `service.container_stopped`,
  `stack.error_rate_crossed` and `play.run_waiting` reads the workspace's enabled destinations subscribed to the event,
  in SQL, inserts one `notification_deliveries` row per destination and event, and returns. The pair is unique, so the
  row is the receipt: an event delivered again, a replay, or every log batch of one failed deploy (keyed by the deploy)
  queues nothing more. The receipt lives until the daily sweep drops finished rows after 30 days, not in a log pruned
  to 50.
- **A relay of its own sends.** Shaped like the integration webhook relay and the audit stream's, it wakes on the
  commit broadcast (a five-second tick only for retries whose wait has passed) and starts each enabled destination's
  oldest due row: destinations in parallel, one destination's sends in order, and never a second send to a destination
  whose send is still in flight, so a pass waits on none of them. A send that went out is recorded even while the
  server shuts down, since Slack and Discord cannot dedupe a repeat; an outcome lands only on a row still pending. A send that fails waits 30 seconds,
  doubling to ten minutes, and is given up after five attempts into the destination's own log. A destination whose
  sends are given up three times in a row is switched off, its queue skipped, and its owner gets an inbox notice. A
  destination that hangs holds only its own queue; nothing on the bus, and so no chat, inbox, live frame or push,
  waits on it.
- **Public addresses only.** A destination takes `https://` URLs, and its client dials through `internal/platform/netguard`
  (moved there from the bot media proxy, which keeps using it): the address is checked after DNS, on every hop, with no
  proxy, so a private, loopback, link-local or cloud metadata address, named directly or behind a hostname, is refused
  at the dial. Whatever went wrong before an answer, a person reads "the destination could not be reached"; only an
  answer from a public address shows its status. A switch for private destinations is the owner's call (NEXUL-232).
- **A destination sends what its owner reads.** Its owner is whoever last set its URL, events or project, so nobody
  points a wider reader's destination at their own endpoint. The inbox's own check (`canOpen`) asks whether the owner may
  open the subject when the row is queued and again just before it is sent, so a URL or owner changed, or access lost,
  while a row waits never sends it; such a row is recorded as skipped with why, so a destination does not go quiet with
  a green last send. Last sends shows only rows about what the reader can open.
- **One permission writes, one reads.** `destinations:write` adds, changes, tests, rotates and deletes;
  `destinations:read` lists them and their logs. Neither is held by default except through the Owner role.
- **Secrets stay in.** The URL and the signing secret are sealed with the instance key and never listed; the list shows
  the URL's host. A webhook added without a secret, or rotated, gets one the server makes, returned once to whoever
  made the call, on the web or over MCP.
- **Email is one more kind.** The kind is a closed list today; email can join it through the instance's mail seam
  (ADR 0224), with an address where the others take a URL, and the same queue, relay, log and owner check.
- **MCP.** `workspace_update` takes `add_destination`, `update_destination` (with `rotate_secret`), `test_destination`
  and `remove_destination`, one per call, and lost its `Local` and `Idempotent` hints. It stays open to a signed-in
  app: a signing secret signs messages to an outside receiver and opens nothing in Nexul, so the tool is not marked as
  minting a credential, but a signed-in app is refused a rotate or a webhook add that would hand it a secret the
  server made (ADR 0204); it may pass its own. `notification_list` takes `destinations` and
  `destination_id`. That text raised `advertisedBudget` from 208,600 to 210,500 characters.

The cost: a row per destination per event, kept 30 days; a subscriber on `deploy.updated`, which fires for every log
batch, so it skips the processed-events record and returns before any read unless the status is failed; and one relay
goroutine with at most one send in flight per destination.

Rejected: sending from the bus subscriber with the bus's retry and dead letters, which let ten dead destinations hold
one event for minutes and, once a hundred outbox rows were stuck behind them, stopped delivery of every topic; rules as
their own entity, when a destination's events and project are the rule; and per-person destinations, which wait for a
later version.

Decided 2026-12-10.
