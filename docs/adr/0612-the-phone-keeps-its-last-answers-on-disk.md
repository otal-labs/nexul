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
  quiet for two seconds, after 30 seconds where it never is, and when the app goes to the background. A frame only notes
  that a query changed. An idle moment stops after about 200 KB of JSON and leaves the rest to the next, so a large board
  holds up other work once and not together with everything else; on the way to the background all of it is written.
- **`kept: false` leaves a query off**: one with a secret or an address that is a credential, a live log or transcript, a
  search, and an answer that is wrong when it is late (who is in a call, an approval, which play works on a ticket, a play's
  runs, a row an edit sends back whole). A ticket's or doc's runs are kept without those still going.
  `hooks/liveTopics.test.ts` lists each with its reason, so a new one is a decision.
- **What is kept is what the phone shows, not what the server sent.** A server's answer holds more than the phone's type
  names: a stack carries its variables' values for whoever may write it. Where the server's struct has such a field, the
  definition names the ones it keeps (`only`, `lib/keptParts.ts`), and the type makes that list complete. Stacks are cut
  down as they arrive, so the cache holds no value either. Tool arguments and output, healthcheck output, a stack's build
  commands, a meeting's link, a published folder's address, an automation's settings and what an input starts from are left
  out the same way. What a screen says must stay true without them: a kept folder is still published, with no address to
  open, a kept automation still runs by hand, and the run sheet holds Run until the defaults are in. Under that, the writer
  drops any field named like a secret (`token`, `env`, `password`…), except in an answer keyed by people's own words, such as
  labels (`wordKeys`), and `hooks/keptFields.test.ts` gives every other kept definition an answer full of them. A secret somebody typed into a message, a doc or a ticket is kept with it.
- **They belong to one sign-in.** Signing out deletes the rows and then the file before it returns, and signing in does so
  again. Each row also carries the server's address and 64 bits taken from the session's token, so what a failed delete left
  is read by nobody else. The token itself stays in the secure store.
- **Losing access takes the answers away, as far as the phone can know.**
  - A 401, 403 or 404 deletes that row, and what is on screen if the server had not confirmed it this launch.
  - Everything kept goes when a frame says the viewer's own access changed, and when `/me`, the workspaces or the viewer's
    role in a workspace is read and grants less than the time before: a permission, a project, an action in one, a
    workspace. The last covers a change made while the socket was closed. A read that was out by then, a patch, and a write
    that settles later can't bring anything back; only an answer asked for afterwards is kept.
  - A rule on one record (a private channel, a folder, a stack) shows in none of those. With no frame, such a record stays
    on disk until it is opened, when the server refuses it, or until it is 30 days unused. The same goes for a role in a
    workspace the viewer hasn't opened since.
  - A phone that is offline shows what it had read until it connects, and one opened after a change made while it was closed
    shows it until the first answers arrive.
- **An update starts with nothing.** Rows carry the build and the id of the update over the air, because nothing proves that
  JSON written by older code still has the shape newer code reads. The first start after an update shows loaders once. A
  build without updates is told from the next by when its config was made (`extra.builtAt`); with neither, nothing is kept.
- **It is bounded.** An answer over 1.5 MB is not kept, nor tried again that launch; one unused for 30 days goes, and past
  400 answers or about 40 MB the least recently used go first. This is done with a write, never at the start.
- **A store that fails is an empty one.** On any database error the file is deleted and nothing is kept until the next launch.
  An answer that can't be turned into JSON costs only itself.

The file is not encrypted. It is in the app's private storage, which the phone encrypts at rest and no other app can read.
A key for it would sit in the same phone's keystore, and decrypting would cost the start what the file saves. Android makes no
backup of the app (`allowBackup: false`); on iOS the file is in Caches, which no backup holds and the system may empty.

Rejected: writing the whole cache as one value, as TanStack's persister does, since one changed message would write
everything and a start would read it all. Freezing the tabs that are not in front (`freezeOnBlur`), or their queries
(`subscribed`): a frozen list runs its first layout again when it is shown, which can move an open thread to its end, and
`subscribed` still sends each stale query again on every tab switch (ADR 0136).

Decided 2026-12-30.
