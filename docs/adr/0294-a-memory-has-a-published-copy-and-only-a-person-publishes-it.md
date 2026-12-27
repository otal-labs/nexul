# A memory has a published copy, and a project can require a person to publish it

A memory steers every agent turn in its project, and a save takes effect at once: one bad edit, by an agent or a person,
changes what every run on every computer is told. Memory proposals (ADR 0238) put a person between a failure and a new
memory, and a stale save is refused (ADR 0269), but nobody stands between an agent and an existing memory. Instances
also rely on that immediacy every day: an agent saves what it learned and the next run reads it. So review is a
project's choice, off unless an Owner turns it on.

Decision: a memory keeps a **published copy** beside its working copy, and agents read only the published one. A
per-project **review switch**, off by default, decides whether a save publishes at once.

- **Two copies on one row.** `memories` keeps its columns as the working copy every save writes (with its versions, as
  before), and gains `published_version`, `published_title`, `published_when_to_use`, `published_body`,
  `published_always_included`, `published_footer`, `published_by` and `published_at` (migration 0257). The footer is
part of the copy, since it sets where in a run's order a memory is read. `published_version` 0 means never
  published. A copy on the row, rather than a pointer into `memory_versions`, keeps every agent read a single-row read
  and lets the version history keep pruning to 10 without an exception. The upgrade publishes every memory as it
  stands, so agents read exactly what they read before.
- **The switch.** A row in `memory_review_projects` (migration 0257) means a project's review is on; no row, the
  default for every project, new and upgraded, means off. The table belongs to memories, so the projects model is
  untouched. `GET`/`PUT /api/memories/review` read it (`memories:read`) and flip it. Flipping needs `memories:publish`
  and `Actor.OnOwnDevice`, the same as the doc folder's Require review (ADR 0279). It writes `memory.review_changed`.
- **Review off (the default).** Every save publishes in its own transaction, by anyone, agent or person, exactly as
  before. Versions, History and restore work as they did, and `state` reads `published`.
- **Review on.** A save (create, update, restore, clone, accepting a proposal) publishes at once only when a person
  holding `memories:publish` makes it in their own browser session. Anything over MCP, any token, and a member who may
  write but not publish saves a draft. A review setting that can't be read counts as on.
- **Turning it off publishes nothing.** Drafts waiting stay drafts. The memory list counts them for whoever may publish,
  who publishes each or discards it. A waiting draft leaves only that way, whatever the switch says later: a save
  onto it, anyone's, stays a draft.
- **A save never carries someone else's draft out.** With review on, a publisher's own save publishes only when the
  stored row had no unpublished changes before it, read inside the write. Otherwise it stays a draft and the person
  presses Publish on what they reviewed, so flipping a flag or moving a memory between folders never sends an agent's
  pending text out unseen. The web's flag changes send `expected_version`.
- **State.** `draft` until the first publish, `published` after; `unpublished_changes` says the working copy differs
  from the published one. Both are derived when the row is read.
- **What agents read.** `memory_list` pages only published memories, in SQL, under their published title. The names a
  turn or a play run lists are the published ones. The workspace list behind search and every token gives anyone not in
  their own browser session the published copies only, so a draft's title never reaches an agent's search.
- **`memory_get` answers the published copy under `published_version`.** A save built on it with that
  `expected_version` is refused as stale once a newer draft waits (ADR 0269), and `edits` are refused while unpublished
  changes exist, since they would land on text the caller never saw. A draft (a never-published memory, or a version
  above the published one) is answered only to its author, between the shared stranger-text markers with a fresh nonce,
  and refused to every other reader.
- **One rule for every read, in the use-case.** Whoever is not a person in their own browser session reads the
  published copy through every route and tool: a memory, a version, the history and its titles, a project's list and
  page, the copy a clone is made from, the version a restore copies, and the label of a memory used as an interview
  source. A call over MCP counts as an agent's whatever signed it in (`Actor.MCP`). A draft is read only by its author, and a tool's
  reply that carries unpublished text has it, title included, between the markers. A version above the published one
  stays a draft after a discard: only the working copy, once it reads the same as the published one, is shown again.
- **A save never replaces a draft its caller was not shown.** A save by anyone who reads no drafts is refused inside
  the write while someone else's unpublished changes wait, whether it sends one field, the published text again or a
  restore: a person publishes or discards first. This holds whatever the switch says now, so a draft left from when
  review was on is never published by an agent's next save. A draft's author keeps saving on it, and a refused save
  names the waiting version. A clone of a
  working copy with unpublished changes is a draft.
- **Events name a waiting save by what is published.** `memory.created` and `memory.updated` for a save that waits as
  a draft carry the published title and when-to-use line (`Draft` before a first publish), since they feed the inbox
  and automations. An open proposal is listed to a token only when it proposed it.
- **Publish and discard.** `POST /api/memories/{id}/publish` takes the `expected_version` the person reviewed, checked
  inside the write as ADR 0269's is, so a save between the review and the click is refused, not published unseen. It
  writes `memory.published`. `POST /api/memories/{id}/discard` saves the published copy again as the newest version;
  a never-published draft is deleted instead. Both need `memories:publish` and the person's own browser session. The
  History dialog's word-by-word comparison is the review.
- **`memories:publish`** is new and Owner-only until a role is given it; no stored role gains it.
- **Proposals stay a person's act.** Accepting a proposal (ADR 0238) already needs a browser session; with review on it
  is also a publish, so it goes to agents only when the person accepting holds `memories:publish`, and is a draft
  otherwise. It is never a way around the switch.
- **Kept as they were.** The interview memory, the decisions log and a new project's starting memories publish on
  every save, an agent's included, even with review on. That is accepted in this version because they already have
  their own guards and would otherwise stall the flows built on them: the interview is built from a person's answers on its own page with its own cap (ADR 0065), the log is an
  append-only record agents write, and the starting memories are the instance's own text.
- **A decisions log nobody has published waits like any memory.** Its first text is whatever its creator wrote, so with
  review on an agent's first log is a draft: no other agent reads it, cites it in a change's context or saves over
  it, until a person publishes it. From then on every entry publishes on save, as above.

- **A draft stays a draft once the memory moves past it** (added 2026-12-27). A person who rewrites an agent's draft and
  publishes leaves the draft a lower number than the published version, where any reader could ask for it by number.
  `memory_versions.draft` is set on each save and cleared on the version a publish makes current, so the read and the
  history refuse it to everyone but its author. Of the versions saved before, those above the published one are marked;
  one below it stays readable, since which of those were published was never kept.

Left for later: a revocation list that takes a memory off computers without deleting it, two-person approval, and
scheduled expiry. One reviewer is enough for now. The MCP tools gained one sentence on drafts, paid for by trimming
their own text: `advertisedBudget` is unchanged.
