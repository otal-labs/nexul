# An integration is an external service with a scoped, revocable token, never in-process code

A third-party integration runs as its own container or binary on the owner's
infrastructure. Nexul pushes events to it as HMAC-signed webhook
deliveries and it calls back through the same HTTP gateway the browser uses,
authenticated by a token scoped to a least-privilege subset of the permission
grid. Running third-party code in-process would put it next to the secrets and
the single SQLite writer, and Go has no sandbox worth trusting; a separate
process is a boundary the operating system enforces for free. The price is
that "install" means "run this companion service", which is acceptable for an
audience already running Docker.

Tokens are revocable and revocation is immediate — it kills both API access
and webhook fan-out — because that is the only lever an owner has over code
they did not write.

Trust is a two-value tier (`verified` or `community`) shown at install rather
than a numeric rating: ratings need volume to mean anything, and a score of
"4.8 from three installs" is worse than no score at all.

Decided: 2026-07-25.

Amended 2026-12-22: a webhook is sent an event only when the person who installed the integration may read what the event
is about, by the rule that decides what an automation of theirs hears (ADR 0095). The token already acts as its
installer, so the webhook said more than the API would. A meeting's events go to no integration (ADR 0168), and
nothing is sent once the installer's account is disabled or removed.

- **Asked twice.** As the event happens, so nothing is kept of one the installer may not read, and again as each delivery
  is sent, so a delivery that waited follows what holds by then. The second question reads the stored event again, which
  alone names who could read a thing that is deleted.
- **A read that fails decides nothing.** The delivery waits and is asked about again, without using up one of its
  attempts, and holds up no other.
- **The delivery list** shows a payload to someone who may read its event, and only ids to anyone else with
  `integrations:read`.
- **Subscribing takes a topic that exists**, and since ADR 0585 one the install's scopes cover.

Amended 2026-12-25 by ADR 0599: a scope opens the routes whose use-case checks it, no longer the ones whose address begins
with its domain. A token made before then keeps what it opened.
