# A stack's checks probe its own hostnames from the server, and a heartbeat pings a token

A container can be healthy while its domain is dead or its certificate has expired, and a job that quietly stopped is
noticed days later. Nexul saw only what its runners report and the requests its proxies count, so nothing looked at a
stack from outside, read a certificate, or noticed a job that never ran.

Decision: a stack in a project keeps checks, each one row in `stack_checks`. An **uptime check** probes one of the
stack's own hostnames over HTTPS from the server on a schedule, and reads the expiry of the certificate it was served
from the same probe. A **heartbeat** gives an outside job a URL to call; no call within its period and grace fails it.

- **The server probes, never the runner.** The server already holds the schedule, the episode and the alerts, and a
  probe from the machine that serves the stack would pass while the outside world could not reach it. A server that
  sits behind the hostname it checks goes out and back through the same public route its visitors take.
- **Only the stack's own hostnames, over HTTPS, on port 443.** A new uptime check picks a hostname the instance
  routes to one of the stack's containers (the exposures it already knows); a person types only the path, which holds
  a path and query, never another host, scheme or fragment. The probe dials through `netguard` (ADR 0227): public
  addresses only, checked after DNS on every connection, no proxy from the environment, no redirect followed (a 3xx is
  an answer, and up), keep-alives off so every probe dials and is checked again, a 10-second limit and at most 64 KiB of
  a body read and thrown away. A hostname that resolves to a private address reads "could not be reached"; checking
  private addresses waits on the owner's switch for destinations (NEXUL-232) and is not built here.
- **A person reads three things.** Up or down with the answer's status code (below 400 is up), or "could not be
  reached" for anything that kept an answer from coming: a refused, filtered or private address, a timeout, a broken
  certificate. No body, header, dial error or answer time is ever stored or shown, so a check cannot map a network.
- **A path's query stays in the settings.** A path may carry a query a probe needs, a key included, so a check's
  default name is its hostname and path without the query, events carry the name and hostname only, and a reader
  without stacks:write gets the path without its query.
- **A hostname that leaves the stack stops the check.** Each pass reads where the instance routes the batch's
  hostnames; an uptime check whose hostname no longer reaches its stack (the exposure removed, or moved to another
  stack) is switched off rather than probed, and `stack.check_switched_off` tells the stack's watchers why it went
  quiet.
- **Bounded by its row.** One row per check holds its state, its open episode, its certificate's expiry and its newest
  30 results as JSON; a probe rewrites the row and never adds one. A workspace keeps at most 50 checks, an uptime check
  probes once a minute at most and once an hour at least, and a heartbeat's period is a minute to a week with up to a
  day of grace. Every check starts switched off, and the migration creates none: the doc's "on by default for exposed
  stacks" is set aside, since anything that runs on a schedule and can push to phones starts off here.
- **One timer for the soonest.** A single loop reads the due checks (at most 50 a pass, eight probing at once), stores
  each result, and sleeps until the soonest `next_run_at`. Adding or changing a check wakes it through the use-case
  rather than the commit broadcast, whose every result write would wake the loop for a second read straight after its
  own pass; a ping only moves a deadline later, so it wakes nothing. No goroutine or ticker per check, and no poll while
  nothing is due. A result that writes an event reads the stack's name and workspace outside the check's write
  transaction and then writes again on the row as it is by then.
- **A start is not a missed ping.** Before its first pass, the loop gives every heartbeat a full period and grace from
  the start, since its job's pings were refused while the server was down, and spreads overdue uptime checks over the
  next minute; a check switched on is first probed within a minute at random. So a restart neither pages for every
  heartbeat nor fires every probe in one lockstep batch.
- **One episode, one alert, one recovery.** Three failures in a row open an episode and two passes in a row close it,
  so a blip of one or two minutes tells nobody. A heartbeat's grace is its tolerance, so one missed deadline opens and
  one ping closes. The episode lives on the row, read and written in one transaction with the result, so a restart
  mid-episode keeps it and a ping racing a probe cannot tell anyone twice. Opening and closing write
  `stack.check_failed` and `stack.check_recovered` to the outbox with the change; switching a check off ends its episode
  with no recovered event, as the error-rate rule does.
- **The same paths out.** The stack's watchers get an inbox notice and a phone push; with crash tickets on, a check
  opens one ticket, keyed `check:<id>` beside the services' and later failures comment on it; with crash notices on,
  the stack's channel gets a post. Notification destinations carry a check failing under their existing **service
  down** event, a stack failing from outside being down too, so no new event or channel is added.
- **Certificates warn twice.** A certificate within 21 days of its expiry writes `stack.check_certificate_expiring`
  once, and within 7 days once more; a renewed one is forgotten and warned about afresh. It tells the watchers and posts
  to the stack's channel, and opens no ticket.
- **The ping route is public and says nothing.** `GET` or `POST /api/heartbeats/{token}` takes a 32-byte random token
  whose SHA-256 alone is stored; the URL is shown once, at creation or after a rotate. It reads no body (at most 1 KiB
  is drained), does nothing but record the ping, records at most one ping per check every 10 seconds, and answers 204
  for a live, unknown or switched-off token alike. Before any read, each client address (an IPv6 one by its /64) may
  ping once a second with a burst of 20, so one address flooding junk tokens never crowds out another's job, and the
  whole instance takes 200 a second with a burst of 400 as a backstop; past either it answers 429. The address is the
  peer's, or the one a trusted proxy names: an instance behind a proxy or a tunnel must set `NEXUL_TRUSTED_PROXIES`, or
  every job pings from the proxy's one address and shares its burst.
- **Only a person's own web session gets a ping URL.** The URL writes a check's state (a ping closes an episode and
  keeps a check up), so it is a bearer credential that outlives whoever was handed it. Adding a heartbeat or rotating
  its URL is refused to a signed-in app's grant, to a personal access token (on a paired computer that token is the
  agent's) and to someone viewing as another member, with a message to do it in the web app; an uptime check and every
  other change stay open to them. `stack_update` is therefore not marked as minting a credential, as `workspace_update`
  is not for a destination's secret (ADR 0227).
- **Configured where the stack is.** Adding, changing and removing a check takes stacks:write on the stack; reading
  them, stacks:read. `GET`, `POST`, `PATCH` and `DELETE /api/stacks/{id}/checks` serve the web's Checks card under
  Settings → Alerts, `stack_get` returns `checks` and `check_hostnames`, and `stack_update` takes `add_check`,
  `update_check` (the same fields and an id) and `remove_check_id`. That text raised `advertisedBudget` by 1,471
  characters, to 215,610. `stack.checks_changed` tells open pages to refetch the stack's checks.
- **Approval gates.** A token with any ask-first tool asks before `stack_update` with `add_check` or `update_check`
  (ADR 0236), since either makes the server send requests on a schedule; removing a check does not ask.

The cost: a row write per check per probe, one result a minute at most; a read of the routes once a pass and of each
probed stack's containers; a read of the stack and its project only on a probe whose status flips or whose episode
opens or closes; and the probes themselves, at most 50 a minute per workspace.

The limit: when the server's own way out fails, every uptime check of a workspace reads unreachable together and each
opens its own episode, ticket and notice within three minutes. Holding a pass where most probes failed and telling the
owners once instead needs an owner notice and a pause state of its own; it is NEXUL-272, built in ADR 0360.

Rejected: a probe per runner (it would need a new frame, and a check from the stack's own machine proves less), a row
per result kept for a week (a table that grows with the probes for a strip nobody reads past half an hour), TCP, DNS and
keyword checks and a public status page (later, as the feature doc says), an Owner switch for private addresses
(NEXUL-232), and a new destination event (a check failing is a service down to whoever reads Slack).

Decided 2026-12-10.
