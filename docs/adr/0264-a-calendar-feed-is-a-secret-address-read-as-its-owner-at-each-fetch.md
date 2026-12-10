# A calendar feed is a secret address, read as its owner at each fetch

People keep their day in their phone's or computer's calendar, not in Nexul's, and miss a due date because they did
not open the app. Calendar apps subscribe to an iCalendar address and refresh it on their own, with no session and no
way to send a header, so the address itself has to be the credential. It reads ticket titles and meeting titles.

Decision: each person may make one feed address, whose secret is a standing read credential held to what they may read
at the moment of each fetch, and only their own signed-in session hands it out.

- **The secret** is 32 bytes from `crypto/rand` in base64url, in the path as `/api/calendar-feeds/{secret}.ics`, the
  heartbeat ping URL's shape (ADR 0240). Only its SHA-256 is stored, in `calendar_feeds (user_id, secret_hash,
  created_at)`, one row per person. The fetch finds the row by hash through a unique index, so nothing compares the
  secret itself. The address is shown once, in the answer that made it; reading the feed later says only whether it is
  on and since when.
- **Made by a person, in their own session.** `PUT /api/calendar-feed` makes it, or resets it so the old address stops
  answering at once. It takes a device session the person signed in to (the web app, or the desktop or phone app, the
  same rule as the heartbeat ping URL), and is refused to a personal access token, a project-held token, a sign-in
  grant, a run, an automation and anyone viewing as the person. A token's access ends when it is revoked and a standing
  address would not, so an agent holding someone's token must not be able to mint itself one. `DELETE
  /api/calendar-feed` switches it off. No MCP tool: the doc asked for none, and minting is the one thing an agent must
  not do.
- **Nothing exists until a person makes it.** The migration adds the table empty; deleting the person deletes the row,
  and a disabled or removed person's address answers as missing.
- **Read as the owner, filtered in SQL, at every fetch.** The workspaces they belong to and the projects where they
  hold `tickets:read` come from the access layer (`ProjectsAnywhere`) each time, so losing a project empties it from
  the feed at the next refresh. Meetings: the ones in those workspaces they organise or are invited to and have not
  declined, cancelled ones left out, each occurrence its own event. Tickets: the ones they develop, due in the window,
  not in a done column, as all-day events. A mailed or stranger-written ticket's title is still the owner's to read.
- **Bounded.** A window from 31 days back to 183 ahead, at most 500 meetings and 500 tickets read in SQL, and at most
  1,000 events written.
- **Anonymous and cacheable, telling nothing.** The route is rate-limited per client address, an IPv6 one by its /64,
  honouring `NEXUL_TRUSTED_PROXIES`, by the limiter the heartbeat route now shares (`httpx.AddrLimiter`). An unknown,
  reset or switched-off address gets the same 404 a made-up one does. The answer is `Cache-Control: private` with no
  ETag, whose changes would tell an onlooker when someone's calendar changed.
- **Times** are written as UTC instants, which every calendar app shows in its own time zone, and due dates as
  all-day dates. `REFRESH-INTERVAL` and `X-PUBLISHED-TTL` suggest an hour; the app decides.
- **Written by hand.** The format rules the feed needs are few (CRLF, folding at 75 octets without splitting a
  character, escaping backslash, semicolon, comma and newline, UTC and all-day dates, stable UIDs), and a table test
  holds them, so no library.

The address leaks wherever a URL does: a proxy's access log, a shared screen, a calendar shared onward. Nexul does
not log request paths; a reset is the answer to a leak, and the guide says so.

Release dates are not in the feed: the first version asks for meetings and due tickets only.

Later: per-project or per-channel feeds, reminders in the feed, CalDAV write, release dates.

Decided 2026-12-10.
