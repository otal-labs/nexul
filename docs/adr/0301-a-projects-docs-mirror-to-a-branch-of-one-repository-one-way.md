# A project's docs mirror one way to a branch of one of its repositories

Builds on ADRs 0017, 0255, 0261 and 0271.

Agents work in a checkout, and the specs they need sit in Nexul docs behind an MCP call. A team that wants specs next
to its code, reviewed in pull requests, copies them by hand, and both sides drift.

Decision: a project may mirror its docs, one way, as markdown files under one folder of one of its attached
repositories, on a branch Nexul owns, `nexul/docs`. Two-way sync, tickets as files and a mapping per folder are later.

- **One way, read-only in git.** Each push builds one commit on top of the repository's default branch that replaces
  the chosen folder with the docs, and force-pushes it to `nexul/docs`. The default branch is never written, so a pull
  request from `nexul/docs` changes the folder alone and a person merges it. Edits made in git are replaced by the next
  push; the header of each file says so. Nexul does not open the pull request itself yet.
- **A file per doc.** `<folder>/<title slug>-<last 8 of id>.md`, with front matter carrying `nexul_doc_id`, `title` and
  `version`, then the body as markdown. Attachments and images stay links to the instance, which need a sign-in.
- **Only docs every reader may open.** A repository's readers can't be listed from Nexul, so the rule is the one the
  retrospective took (ADR 0271): a doc goes out only when every member who reads docs in the project (in it, holding `docs:read`) may open it.
  A doc under a folder or doc deny for anyone, a trashed or archived doc, and a change request's proposed text stay
  out. A project with more than 200 members, too many to check, mirrors nothing and says why.
- **Off until an Owner turns it on.** It sends data out of the instance, so it ships off. Saving, pushing now and
  removing the mirror take `docs:publish`, the verb that already makes docs public (ADR 0255), and a person's own browser
  session: a token, an agent's sign-in, MCP or viewing as someone is refused. No new permission. Agents read the
  mapping and its last push in `project_get`'s `docs_mirror`; there is no tool that sets it.
- **On change, never on a timer.** The mirror loop waits on the commit broadcast for writes to docs, folders, rules,
  members and its own rows. Each pass hashes the file set and pushes only when the hash differs from the last one tried,
  so one change is one push and a commit that changes nothing pushes nothing. A failure is kept on the row with its
  reason and is not retried until the files change or someone presses **Push now**, so its own write can't loop.
- **Credentials.** On GitHub each push mints an App token limited to that one repository with `contents: write`, never
  cached, handed to git in its environment and never its arguments, and masked out of any error text. The row and the
  API never hold or show it. A development server may point every repository at a local bare repository with
  `NEXUL_DOCS_MIRROR_REMOTE_DIR`.
- **The way back.** Removing the mirror stops it; the files already pushed stay in the repository.

Left out: two-way sync and conflicts, tickets as files, a mapping per folder, opening the pull request, events for a
push finished or failed, and a live frame. The last push's outcome is read from the settings card and `project_get`.

The pass rebuilds every enabled mirror's file set on each commit to the watched tables; with many mirrors, passes
should be keyed by project.

Guards on what the repository holds, since anyone who can commit to it may not be an instance member:

- The clone checks out with `core.symlinks=false`, and before anything is deleted or written each part of the folder's
  path in the checkout must be a real folder, never a link or a file, so a link in the repository can't point a write
  outside the clone.
- A repository whose default branch is `nexul/docs` is refused, and so is a `nexul/docs` branch whose tip the mirror
  didn't commit: people's work on it is never force-pushed over.
- The folder can't be the root or have a part starting with a dot (`.git`, `.github`), whose contents a merge would replace.
- Turning the mirror on mints the push credential first and refuses with a plain message when it can't: the App's
  default manifest asks only for Contents: Read, and widening that for every new App is left to the owner.

Not built yet: telling the person who turned it on when a push fails; the card shows it. The GitHub push path has not
been run against a real git host.
