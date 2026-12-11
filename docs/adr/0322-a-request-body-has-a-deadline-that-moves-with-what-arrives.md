# A request body has a deadline that moves with what arrives

The server bounded how long a request's headers may take (ten seconds) and nothing after them. Go's server waits for a
declared body before it sends an answer the handler wrote without reading it, so a request with `Content-Length: 1000`
and two bytes of body, with no credential at all, held its connection and a goroutine for as long as its sender liked:
the 401 was never sent. One sender could use up the server's connections.

Decision: every request with a body, on every route, reads it under one moving deadline
(`httpx.BodyDeadline`, mounted around the whole router).

- **The allowance is `BodyGrace` (30 seconds) plus the bytes that have arrived at `BodyRate` (16 KB a second)**, at
  most `BodyCeiling` (10 minutes) in all, and never more than `BodyGrace` without a byte arriving. Only time spent
  waiting on the body counts. A stalled or trickling body is cut at 30 seconds, one that sent a lot and then stopped
  30 seconds after it stopped, and any body at 10 minutes: a 32 MB save at 64 KB a second fits. The server also
  closes a kept-alive connection that sends no next request for two minutes (`IdleTimeout`).
- **When it runs out the read fails.** A handler waiting on the body gets the error; a handler that had already
  answered has its answer sent and the connection closed.
- **It is lifted when the body ends**, so an answer streamed long after the request (the MCP endpoint's, a log tail's)
  is never cut by it, and a request with no body (a socket's upgrade, a GET) never gets one.
- **No route is exempt by name.** A long upload needs no exemption, since its deadline moves while its bytes arrive.
  An exemption would also reopen the hole on that route: the wait happens before a 401 is sent, so a sender with no
  account reaches it on any path. The routes that take the largest bodies are `POST /api/attachments`,
  `POST /api/imports/uploads`, `POST /api/ci-reports`, `POST /api/inbound-email`, any JSON save (up to 32 MB) and
  `/openobserve/`.
- **A handler with a tighter rule takes the deadline over** (`httpx.OwnBodyDeadline`), so one rule holds on one
  request: the public gate (ADR 0255, ADR 0300) does, as it reads a body whole before a handler runs. Until it does,
  the server's deadline applies, so a public route that refuses or never reads a body is covered too.

Rejected: `http.Server.ReadTimeout`, one fixed time for headers and body together, which cuts an honest long upload
or leaves a stalled one far too long; and `Connection: close` on each refusal, which every handler and middleware
that refuses would have to remember.
