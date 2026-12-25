# A status page shows strangers only what an Owner typed

A team whose app has users needs a page those users can open to see whether it is up and what the team knows. Nexul
already holds each stack's service outages, error-rate episodes and check episodes (ADR 0240), and each outage and error-rate episode has a page of its own for the team (ADR 0259), but only signed-in people
could read them, and teams copied them into a separate status tool by hand.

Decision: a project can have one public **status page** at `/pub/status/<address>` on the instance. It is read by
strangers, so what it may show is the design.

- **Only what an Owner chose.** The page shows its title, each listed stack under a display name an Owner typed, the
  stack's state, and its incidents as a start, an end and a one-line summary. Never the stack's own name, a hostname, a
  path, a service or container, a status code, an error or response text (a check's answer is stranger-controlled), a
  deploy, a person, a ticket or anything from a crash ticket. A listed stack starts with an empty display name in the
  web, so an internal name reaches strangers only if someone types it.
- **State from the stretches.** A listed stack with an open episode of an enabled check is **down** (failing from
  outside is down, as ADR 0240 has it); one with an open service outage, error-rate episode or unhealthy container (ADR 0601) is **degraded**; else
  **operational**, all from the stretches still open: a check that failed and recovered inside an outage still open
  leaves the stack degraded, not down. The page's banner is the worst of them, and a page with nothing listed says so
  rather than claiming all is operational. Acknowledging an episode (ADR 0259) changes nothing on the page: it says
  someone is on it to the team, and strangers read the episode's state alone.
- **An incident is a stack's overlapping stretches.** A listed stack's outages, error-rate episodes and check episodes
  that overlap fold into one incident, open while any is; an open one is as bad as its stretches still open, a past one
  as bad as the worst it was. Its id is the id of the stretch that opened it. The page shows open incidents however
  old, and those whose stretches ended in the last 30 days, so one that began before the window keeps its id and its
  Owner's line; at most 30 from at most 200 stretches. Counting stretches per service would tell strangers how the stack is built.
- **The default summary says only the state:** "Outage" for a check's episode, "Degraded performance" for the rest. An
  Owner may write one line of their own (at most 200 characters) on any incident the page shows, open or past, and
  clear it to put the default back; rewriting it as things change is how the page is updated by hand. One line, not a
  timeline of updates: a timeline is a later step.
- **Check episodes are kept.** A check's row held only its open episode and forgot it on recovery, so a recovered
  outage would vanish from the history. The check repo now writes a closed episode to `stack_check_episodes` in the same
  transaction that ends it: by recovery or switching the check off (ending at its last result), or by deleting it
  (ending at the delete), so removing a failing check leaves its incident and its Owner's line in the history. The rows
  outlive the check and go with the stack, and are kept without a retention limit for now.
- **An Owner's act, in the web app.** Saving the page or a summary takes `stacks:publish`, a new verb on stacks that no
  shipped role holds (only an Owner, until a role is given it), on the project and through each listed stack's own
  rules, so a rule that denies it on a stack keeps that stack off the page and its incidents' lines unwritten; and a
  person's own device session (`Actor.OnOwnDevice`): a personal access token,
  a signed-in app's grant, an automation, a view-as and a call with no person are refused, whatever they hold, as a
  heartbeat's ping URL is (ADR 0240). No MCP tool changes the page, and none reads it: its settings are a person's choice
  of what strangers read, and the tools' text is at its cap. Reading the settings takes `stacks:read`.
- **Nothing public until chosen.** No page exists until an Owner saves one; it goes public only with at least one stack
  listed. Switching it off drops its address and switching it on mints a new one (128 random bits, unrelated to any id),
  so an old link never comes back. Deleting a listed stack takes it off the page; deleting the project deletes the page.
- **Off at once.** Every request reads the page's row by its address fresh (one point read, joined to its workspace),
  so a page switched off, or one in an archived workspace, answers the next request exactly as an address that never
  existed. Answers are `no-store`. A listed stack leaving the page, by a save or by its delete, moves the page's version
  through a trigger, so its display name is gone on the next request too.
- **Busy without making the instance busier.** What the page shows is read in one statement over the listed stacks,
  every source searched by stack through an index (the open parts through the open-only indexes), and kept in memory per
  page for 30 seconds or until the page's version moves, which every save and summary does. So a page read by
  thousands costs one point read per request and one statement per 30 seconds, and a request writes nothing.
- **The doc sites' gate, shared.** The per-address limit (an IPv6 client by its /64), the ceiling of four public
  requests reading at once with a two-second wait for a place, the 10-second cap and the headers that keep an answer
  uncached and unable to run anything moved from `internal/docs` to `internal/platform/publicweb` (ADR 0255), and one gate
  serves both: a status page and a doc site spend the same budget. The page has no script, says `noindex, nofollow`,
  and its address sits under the `pub` path ADR 0255 already reserved.
- **Who sees the address.** Anyone with `stacks:read` in the project reads the settings, the address included: the page
  is meant to be linked from the product's own site.
- **Events.** A save or summary writes `stack.status_page_changed`, so an open settings page refetches and the audit log
  records it.

The page's address is stored in the clear, as a doc site's is: a status page is meant to be linked from a product's own
site, so its Owner must be able to find its address again.

Left for later: subscribers (email, RSS, webhooks), uptime bars, a timeline of updates per incident, a custom domain,
an option to let search engines index the page, and the phone app.

Rejected: listing checks rather than stacks (a stack is what its users know; its checks are how the team watches it),
showing the stack's own name until an Owner renames it (an internal name would be public by default), a summary from
the crash ticket's title (internal text, and a stranger's error message can reach it), and a cache that also held the
page's row (switching it off would then take up to 30 seconds).

Decided 2026-12-10.
