# Each phone query declares the topics that refresh it

How a cached read on the phone stays current was spread over three places: the
hooks file held the key, the fetcher and the stale time; a table in
`useLiveEvents` mapped topic strings to keys; and a set of "detail keys" with a
payload sniffer decided which record a frame named. A query cached forever
(`staleTime: Infinity`) needed a row in that table, and the only guard was a
test that scanned the source for the pattern. Topics were plain strings, so a
typo was silent.

Decision: every phone query is one `defineQuery` call in its hooks file
(`native/src/lib/liveQuery.ts`) naming its key, its fetcher and `refreshes`,
the topics that refresh it and how each frame finds its entry:

- `"all"`: every cached entry under the key.
- `{ key: (payload) => … }`: the entry whose first key argument the payload
  names (a workspace, project or conversation).
- `{ record: (payload) => … }`: the record the payload names, matched by the
  id in the key or by the cached record's own id, so a ticket a link opened by
  its key is reached too (`recordQueries`).
- `{ patch: (client, payload) => … }`: the frame carries the change and is
  written into the cache with no request (chat messages).

Topic names and payload shapes are the generated event catalog's
(`@otal-labs/nexul-sdk/events`, ADR 0045), imported as types only: a misspelled topic or
a payload field the catalog does not carry is a type error. `tsconfig.json`
maps the specifier to `sdk/src/events.generated.ts`; Metro never resolves it,
because Babel erases a type import and `no-restricted-imports` rejects a value
import, so no SDK code reaches the app. Jest maps the same path, so tests can
dispatch the catalog's own fixtures.

Two things are derived from the definitions instead of kept by hand:

- The live dispatcher. Each definition registers as its module loads, which is
  before anything can cache an entry under its key; a frame reaches exactly the
  queries that list its topic. A frame whose payload lacks the field falls back
  to every entry under the key. The one rule outside the definitions stays in
  `useLiveEvents`: a change to the viewer's own access refetches everything.
- The stale time. `untilPushed: true` caches a query until a topic refreshes it
  and refetches it only on foreground and reconnect, because the socket is
  closed in the background and frames sent then are lost. A definition with
  `untilPushed` and no topic is a type error, and throws if cast past it.
  Everything else keeps TanStack's default and refetches when a screen mounts.

`untilPushed` is a claim that the listed topics cover every change to the
data, which only a person can make, so it stays opt-in rather than following
from having any topic at all. Hidden tabs still refresh on foreground: making
them wait until shown would need TanStack's `subscribed`, which turns every tab
switch into a remount and refetches each stale-time-zero query on it, so it
waits until more of the tabs' queries are cached until pushed.

Decided 2026-10-09.

Amended: a topic the server pushes to the socket itself and never publishes to the catalog (`play.run`, the running
play's newest step, one of `directLiveTopics`) is declared beside the catalog's in `liveQuery.ts`'s `DirectPayloads`,
its payload typed by hand from the Go frame, so a query follows it the same way and the per-topic catalog test leaves
it to the tests of the queries that declare it.

Amended 2026-12-22: a return to the front refetches at once while the socket is still opening, so a change made between
the two reached neither. Refetching again once it opens would close that at 35 requests on every return. Instead the
server does: the phone asks for a socket's ticket before it reads, the ticket remembers where the live feed stood, and
the socket it opens is first sent the frames published since (`live.Hub.Mark`). The hub holds frames only while a ticket
can still open a socket, at most the newest 256, and asks who may read each one as it is sent. A socket that needed an
older one is sent `live.missed` instead and its client reads everything again, as after a reconnect. A reply being
written is never held, since its next frame repeats it whole. No request is added, and nothing is sent when nothing
changed. The web's sockets open with the same tickets. A page load, or the phone's first launch, sends its first reads
before it asks for the ticket, so a change in that moment can still be missed there. A restart forgets the tickets, and
the connect that then fails is caught up by a refetch.

Amended 2026-12-30: a return to the front, or to a connection, reads only what the screen in front holds. Every routed
screen gets its own query client over the app's one cache (`ScreenReads`, set as each navigator's `screenLayout`), whose
`refetchOnWindowFocus` and `refetchOnReconnect` ask whether that screen is in front. A hidden screen's queries are marked
as behind instead, and read once when it is shown; until the server has answered, a query cached until pushed counts as
stale, so a screen opened anew reads it too; what nobody had on screen at the return is marked the same way. A frame's
patch does not clear the mark. This is not `subscribed`: the
hidden screens stay subscribed to frames, and a tab switch with no return before it reads nothing. A session that has
visited every tab sends 7 reads on a return instead of 35. The cost is that a hidden screen shows its last answer for a
round trip when it is opened after a return.
