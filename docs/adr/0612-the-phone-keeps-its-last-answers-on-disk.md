# The phone keeps its last answers on disk, and shows them before it asks

Builds on ADR 0136.

The phone held what it read in memory, for five minutes after the last screen that used it closed. So every cold start, and
every screen opened again later, showed a loader until the server answered.

Decision: the last answer of each `defineQuery` is kept in a SQLite file of its own (`native/src/lib/keptAnswers.ts`) and is
the query's initial data, read when the query is made. A screen opened before is drawn in its first render, and read again
behind it.

- **A kept answer is stale until the server has answered once.** Frames sent while the app was dead are lost, so even a
  query cached until pushed is read on each mount until then. That is noted per query and not told from a time: a frame
  patched into a kept answer makes it look new, and one read back from disk in the middle of a launch missed frames too.
- **Only facts are written.** A value patched while a write is out waits until every write has settled. After a refusal it
  waits for the server's own answer, since which write changed which query isn't known. Messages still being sent are left
  out of their thread.
- **Nothing is written per change.** Changed queries are gathered and written in one transaction once the cache has been
  quiet for two seconds, and when the app goes to the background. A reply that streams in is turned into JSON once.
- **`kept: false` leaves a query off**: one with a secret or an address that is a credential, a live log, a search, and an
  answer that is wrong when it is late (who is in a call, an approval, a row a switch sends back whole).
  `hooks/liveTopics.test.ts` lists each with its reason, so a new one is a decision.
- **They belong to one sign-in.** Signing out deletes the rows and then the file before it returns, and signing in does so
  again. Each row also carries the server's address and 64 bits taken from the session's token, so what a failed delete left
  is read by nobody else. The token itself stays in the secure store.
- **A refusal takes the answer away.** On a 401, 403 or 404 the row goes, and so does what is on screen if the server had
  not confirmed it. A change to the viewer's own access deletes everything kept. A phone that is offline when a project is
  taken away still shows what it had read of it, until it connects.
- **An update starts with nothing.** Rows carry the build and the id of the update over the air, because nothing proves that
  JSON written by older code still has the shape newer code reads. The first start after an update shows loaders once.
- **It is bounded.** An answer over 1.5 MB is not kept, one unused for 30 days goes, and past 400 the least recently used go
  first. This is done with a write, never at the start.
- **A store that fails is an empty one.** On any database error the file is deleted and nothing is kept until the next launch.

The file is not encrypted. It is in the app's private storage, which the phone encrypts at rest and no other app can read.
A key for it would sit in the same phone's keystore, and decrypting would cost the start what the file saves. Android makes no
backup of the app (`allowBackup: false`); on iOS the file is in Caches, which no backup holds and the system may empty.

Rejected: writing the whole cache as one value, as TanStack's persister does, since one changed message would write
everything and a start would read it all. Freezing the tabs that are not in front (`freezeOnBlur`), or their queries
(`subscribed`): a frozen list runs its first layout again when it is shown, which can move an open thread to its end, and
`subscribed` still sends each stale query again on every tab switch (ADR 0136).

Decided 2026-12-30.
