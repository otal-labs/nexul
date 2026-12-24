# A stack takes Sentry-protocol errors at its own DSN

Amends ADR 0168.

Amended by ADR 0594: the fingerprint leaves out a bundle's content hash, and a message's URLs, email addresses and quoted
values.

Nexul saw a container crash and a stack's 5xx share, never the exception inside the app behind either. Teams that want
that run a second tool beside Nexul. Every mainstream language already has an official Sentry SDK, and the SDKs only
need a DSN and an endpoint that speaks their envelope format.

Decision: a stack can turn on error tracking, which gives it a DSN `<scheme>://<key>@<instance>/<number>`. The SDKs post
to `POST /api/<number>/envelope/` with the key in `X-Sentry-Auth` or `?sentry_key=`, plain, gzip or deflate. The crash
intake (ADR 0168) reads the envelope's `event` items and reads past every other item type, so transactions, sessions,
client reports and attachments are accepted and dropped. An event joins its stack's group of the same fingerprint:

- **An exception by type and top frame.** The newest exception's type and its newest in-app frame (else its newest
  frame), by module or file and function, never line number, so an edit elsewhere in the file keeps the group.
- **A message by its text with ids masked.** UUIDs, hex ids and numbers are masked, so `user 41 not found` and
  `user 42 not found` are one group. The exception's own message never splits a group.

A new group opens one ticket in the stack's project, of its `bug` type (else its first type), filed by the instance's
own "Error tracking" automation (reporter kind `automation`), with the stack trace, release, environment and tags inside
one code fence. Every `@` in that title and body is swapped for a full-width look-alike, since a ticket's text is read
for @-mentions and nothing an app sends may notify a person; repeats raise the group's count and last seen, and once a minute a
running `error-count.md` note on the ticket and an `error.group_updated` frame carry the count. A new group publishes
`error.group_created`. A group can be resolved, archived and reopened; neither stops it counting, and nothing reopens
a resolved group on a new event yet.

- **SQLite, one row per group.** `error_dsns` holds a stack's DSN, its number an autoincrement id so a DSN turned off
  never comes back; `error_groups` holds the count, first and last seen and the newest event's kept fields. Events are
  not stored one by one.
- **Hard limits.** Per DSN, 120 events a minute and 20 new groups an hour; per stack, 500 groups seen in the last 30
  days. Over any of them the endpoint answers 429 with `Retry-After` and `X-Sentry-Rate-Limits`, which the SDKs honour,
  holding back every event until then. Every envelope spends one of the minute's events, whatever its items, and parsing stops at 120 events. A known group never spends a new-group slot. The hourly slot is taken before the write and given back when the event joined
  a known group, so parallel requests can't all pass it; the per-stack count and the insert share one serialized write.
  The per-DSN counts live in memory in the one server process. The key is checked before the body is read, and the body
  is capped at 1 MB after decompression, and an item's length is checked against the bytes left before anything is
  allocated for it.
- **Thirty days.** A group unseen for 30 days leaves the lists, and the daily retention sweep that already purges the
  outbox and deploy logs deletes it. Its ticket stays.
- **Kept fields, not scrubbing rules.** An event keeps its level, platform, release, environment, server name, message,
  up to 3 exceptions of up to 30 frames (file, module, function, line, in-app), up to 20 tags and the request's method
  and URL without its query, each cut to what the ticket and the Errors tab show; an event whose JSON would still pass 64 KB
  (hostile text inflates under escaping) is kept without its frames and tags, so a stack's groups stay under 32 MB. Request bodies, headers, cookies, query strings, user data, breadcrumbs and local
  variables are never stored, whatever the SDK sends. In what is kept, a URL's userinfo and query string are masked.
- **The ticket widens the audience.** The Errors tab takes `stacks:logs`, but the ticket each new group opens copies
  its newest event's trace, message, tags and request line into the project, where everyone with `tickets:read` reads
  it. A team that keeps secrets in exception messages should not turn tracking on for a stack whose project is wider
  than the people who read its logs.
- **Stack permissions, no new area.** Reading a stack's errors takes `stacks:logs`, since an event carries what the app
  printed, as its container logs do; switching tracking and changing a group takes `stacks:write`. A new permission
  area would have needed every existing role backfilled before anyone could see the tab.
- **Its text is a stranger's.** Whoever holds a DSN writes the exception's text, and a browser app's DSN is in its code.
  So the ticket counts as written by a stranger, as a mailed one does (ADR 0253): no auto play, sweep or automation runs a play on
  it at any moment, an agent or a token can't start one (ADR 0281), prompts fence its title, and a ticket it is merged
  into counts as one too (ADR 0265). A person still runs a play on it by hand. It is told by its reporter, because the group behind it is
  deleted after 30 days and the ticket stays. A container crash's ticket is not one: Nexul writes it from the service's
  name and exit code. The first version let auto plays start on these tickets.
- **A title is one plain line.** The type, the message and the top frame are the sender's, so the group's title and
  culprit lose hidden characters and line breaks. The fingerprint still reads the text as sent, so stored groups keep
  taking their events.
- **Two tools.** `error_group_list` and `error_group_update`; the advertised MCP budget rises by what they cost after
  trimming their text, to 208,600 characters.

The cost: an event folds into one update, and a new group adds a count, an insert and a ticket. A
burst's last minute shows on the ticket's note only when the group's next event arrives. Group search goes through the
group's ticket. A Brotli-compressed envelope is refused with a 400 that names the encodings taken.

Rejected: storing events in OpenObserve, which a self-hosted instance may not run and which can't upsert a group;
keeping every event for 30 days, which a crash loop at the rate limit turns into gigabytes; and a ticket only past a
count, which hides a rare error that matters.

Decided 2026-12-09.
