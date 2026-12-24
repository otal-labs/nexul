# A line for each finished request, sampled when it was quick

The server logged a request only when it answered 500 or more, so nothing in the log store said which routes are slow, and
a slow request had nothing to be compared with.

Decision: `logging.Observe` writes at most one such line when a request ends. A failure keeps its line (`http request failed`, or
the panic's) and gains `duration` and, on a signed-in API route, `path`. Any other request may get an info line, `http request`, with
`request_id`, `route`, `status`, `duration`, `sample_rate` and `suppressed`. `duration` is the attribute a tool call's line
already has, in nanoseconds, so one filter reads both.

- **Which are written.** Every request of a second or more, every refusal (400 to 499), and one in ten of the rest, picked at
  random: a counter would fall in step with a page that always sends the same ten requests. `sample_rate` is how many requests
  a line stands for, 10 on a sampled one and 1 on the others. A refusal that took a second counts as slow, so quick refusals
  cannot hide it. An informational answer (1xx, but for 101) is not the status: the one after it is.
- **What is no failure.** When the client left and that is what stopped the work (`context canceled` on both), the line is an
  ordinary one with status 499: a closed tab is no fault of the server. Work the server itself cancelled, or that ran out
  of time, is still a failure. The page a waking preview shows answers 503 on purpose and says so (`httpx.NoteIntended`), so
  it gets an ordinary line too; one for a copy that could not be started does not say so.
- **A bound on each kind.** Anyone on the internet can cause a refusal, a quick answer from a public route, or a slow one by
  reading it slowly, so none may fill the disk: 5 refusals, 5 sampled lines and 100 slow ones a second, each kind counted apart
  so that a flood of one hides no other. `suppressed` is how many lines of the kind were left out since its last. The requests
  of a kind are the sum of `sample_rate` × (1 + `suppressed`). The left-out ones have no route: counting them on the next line's
  route would blame whatever came after a flood. Failures have no bound, as before.
- **The route is a pattern, never the path.** A bot's webhook, a heartbeat, a calendar feed and a share link carry their
  credential in the path, and other paths hold a name or an address. Each mux tells the observer which pattern it matched, the
  innermost first, so a request under `/api/` names its own route. One refused before it was routed, such as for a missing
  session, or that matched nothing further in, names the prefix (`GET /api/`). The method is in `route` alone; one the sender
  made up reads `OTHER`, since it may be as long as a header.
- **A cut body has the pattern too.** `request body cut` (ADR 0322) named the path, so a stalled post to a bot's webhook logged
  a live token. The observer writes it now, with the pattern, how much arrived and the sender's address, at most 5 a second.
- **A failure adds its path.** Its `route` is the same pattern, so failed, slow and ordinary requests compare by one field. When
  a whole route under the signed-in `/api/` gateway failed, the line also has `path`, with tokens hidden, because a failure is
  looked up by its record. No other line has one, because the path may be the credential: a bot's webhook, a doc's share link
  under `/pub/` (whose secret has no shape to hide it by), or either sent with a method or to a route that does not exist. A
  request that failed before the gateway routed it names only `GET /api/`. A new public route is left out without being
  listed. The cause and a panic's text have tokens hidden too, since an error may quote what the address held.
- **What is left out.** A socket and an event stream last as long as the client stays. They are told by the connection being
  taken over and by the answer's content type, not by a list. Three routes are listed (`quietRoutes`): the readiness probe,
  the web app's files, and `/openobserve/`, whose requests would otherwise be written into the store they read. Each still
  logs a failure.
- **No personal data.** No address, browser, user or query string is on the line; only a cut body's names who held the
  connection open. A failure's line has none of them either, and
  knowing which routes are slow needs none. The audit log says who changed what.

The duration runs until the handler returns, so it holds the time a client took to send its body and to read a large download.

It is no setting: the bounds hold on any instance, and a reader scales a count by what the line says.

Rejected: a line for every request, which on a busy instance is mostly quick reads nobody looks at; timing in the browser,
which sees neither agents nor webhooks; and a bound per route or address, which costs a table that a flood can fill.

Decided 2026-12-24.
