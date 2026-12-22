# Doc folders nest, and a folder's rules reach everything inside it

ADR 0096 kept a project's doc folders one level deep and called a series inside a series a naming convention. People
grouping docs per client, and inside that per stage, ran out of room: one level meant a flat row of "Acme drafts",
"Acme signed", "Globex drafts" folders.

Decision: a folder may sit inside another folder of its project, up to ten folders deep.

- A folder carries `parent_id`, empty at the top level. Migration 0166 adds it and leaves every existing folder at the
  top, so an upgraded instance looks as it did. A name is unique among its siblings ignoring case, so two folders may
  share a name under different parents.
- Ten deep (`docs.MaxFolderDepth`, a top-level folder being one) is checked inside the write, counting the folders
  inside a moved folder too. The access reads walk folders recursively and stop at 100 levels as a guard; without a cap
  on the writes, a folder nested past that guard would slip out from under its ancestors' rules, so the writes hold the
  tree well inside it. The same check refuses a parent from another project, or one deleted after the use-case looked.
- The default folder, Main, stays at the top level: it can be renamed and hold folders, but never moved or deleted.
- A folder moves into another folder of its project, or to the top, with everything inside it, through
  `POST /api/docs/folders/{id}/move` and `project_update`'s `doc_folders.update[].parent_id`. It never goes inside
  itself or a folder within it; the storage write checks that inside its transaction, so two crossing moves can't make
  a loop. A move publishes `doc.folder.updated` with `previous_parent_id`.
- Deleting a folder deletes every folder inside it, and their rules, and moves all their docs to the deleted folder's
  parent, or to Main for a top-level folder; no doc is ever deleted. It publishes one `doc.folder.deleted` per folder,
  the deleted one first, so every consumer of the topic keeps working unchanged. Moving the folders inside up a level
  instead was rejected: their names could collide with the parent's folders, and a delete that half-fails is worse than
  one that takes the subtree.
- A folder's rules reach every doc and every folder inside it, at any depth. The chain from ADR 0148 becomes the
  project, each folder from the top down to the doc's, then the doc, the nearest rule winning. The access reads stay one
  statement each: a recursive query walks a doc's folders for its rules, and the doc list's turns walk the project's
  folders top down, so a sub-folder inherits its parent's answer unless its own rules turn it. A rule that stopped at
  the folder it names was rejected: a Deny on "Clients" that left "Clients / Acme" open would be a leak nobody expects.
- Creating, moving and deleting a folder take `docs:write` in the project, as ADR 0096 set for folders, not a right on
  the folder itself. A writer can lift a folder out from under a Deny on its parent by moving it, as deleting the parent
  always could; a rule that must hold against every writer belongs on the project or the docs.
- A reader without `docs:write` sees the folders holding a doc they can open and every folder those sit inside, so the
  tree never shows a folder without the way to it.
- The web list nests a folder's folders above its docs, stepped in one level each, and a folder's count takes in every
  doc inside it. A folder's path ("Clients / Acme") names it in pickers and the doc's breadcrumb.

Amended 2026-12-10: **an action on a thing needs the right to read it.** The nearest rule still wins for each action,
and then a rule that denies `docs:read` on a doc, on a folder around it or on its project takes every other action
there with it, a nearer Allow of that action included: writing, deleting, locking, the thread, publishing, cloning,
managing its rules, and creating or moving a doc or a folder into it. Each action was decided alone before, so someone
denied Read on a folder who held Write through a role could rename, archive and trash docs that answered not found to
them, and delete the folder, which lifted the Deny with it. So the folder routes now ask `docs:write` on the folder
through its rules, not only in its project, and a writer no longer sees a folder whose Read a rule denies them unless
it holds a doc they can open; the two sentences above that say otherwise no longer hold. A stack already worked this
way (`RequireStack`). A role that simply lacks `docs:read` is not changed here.

On upgrade: anyone with a Read Deny on a project, a folder or a doc loses Write, Lock, Delete, Threads, Publish and
Clone there, and a folder whose Read is denied to them leaves their folder list. Nothing is rewritten; lifting the
Deny gives it all back.

Amended 2026-12-11: the same rule holds for tickets, memories and channels. A rule that denies `tickets:read`,
`memories:read` or `channels:read` takes every other action of that domain with it where it applies: a project's
tickets or memories, or one channel. A play's See (`plays:read`) already gated its other actions and is unchanged.
On upgrade, anyone with such a Deny loses that domain's write, delete and post there.

Amended 2026-12-22: the folder list says what the caller may do with each folder (`actions`, of `docs:write` and
`docs:publish`), the project and the folder's rules both read. The web had shown a folder's menu from the project alone,
so it offered Rename, New doc, Move and Publish where a rule on the folder refused them.

Amends ADR 0096, whose one level and rejection of nested folders no longer hold, and ADR 0148, whose chain now holds
every folder around a doc. Decided 2026-11-19.
