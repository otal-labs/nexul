# A starting server answers with its progress

A server used to open its port only once it was ready to serve: the database opened, a staged restore swapped in,
the snapshot taken, every migration applied, the file compacted and the services wired. On a real-sized database that
is seconds to a minute, and during an upgrade every request in that time got the reverse proxy's 502. Someone opening
Nexul saw an error page; a tab already open saw requests fail with no word on why.

The server now opens its port first. Until the routes are ready, every request gets a `503` with `Retry-After: 2`
and the step the start is on: copying the database, migration k of n, compacting, starting the services. A browser
asking for a page gets a small page (`server/cmd/starting.go`) built from the public pages' tokens, which polls
`/api/starting` and reloads when anything but a 5xx answers; every other request gets the step as JSON under
`starting`. The web app asks `/api/starting` whenever its live socket drops, so an open tab shows the same progress in
its update banner and hands over to the existing "updated, reload" offer.

Why a 503 and not a page that passes for the app: the install's health check and the crash-test harness wait for a
200, so they keep waiting through the start, and an agent or runner retries a 503 as it did a refused connection.
Why `/api/starting` exists only before the routes: once the server serves, the path is an unknown route, and that
answer is the signal to reload, so nothing has to be added to the served routes or kept in step with them.

Not covered: the moment between the old process closing its port and the new one opening it, and the seconds a
rollback (ADR 0326) holds the server stopped, still reach the proxy as 502. A tab loaded from a release before this one
has no code to ask, so it shows only the reload offer.

Decided: 2026-12-16
