# Jira Cloud is an import source, read at a public site

Teams on Jira could only move by copying tickets by hand. Imports already read GitHub, Linear, Trello, Asana and Notion
through one framework (ADR 0201): a source reads and describes, and the framework maps people and statuses, writes the
records, skips what came in before and resumes after a pause. Jira is one more `Source`, not a second importer.

Decision: `import_run` and `POST /api/imports` take `source: jira`, the project's link in `from` and `email:token` in
`credential`, kept sealed and deleted when the import ends like every other source's credential.

- **Cloud only.** It reads Jira Cloud's REST API v3. Jira Server and Data Center speak an older API and are later.
- **Where it reads.** The person names the site, so the default client dials public addresses only, checked after DNS
  on every hop (`netguard`), through no proxy. The shared REST reader turns a refused dial into an invalid import rather
  than a passing failure, so an import aimed at the instance's own network fails once instead of retrying.
- **Paging.** Issues are searched with `/rest/api/3/search/jql` in key order, and each page starts a new search after
  the last key it read (`key > "ABC-12"`). That key is the import's cursor: Jira does not say how long a
  `nextPageToken` lasts, and a resume may come hours later. Comments past those the search returns are read from the
  issue's comment endpoint by `startAt`.
- **Statuses by category.** Jira projects carry many statuses, so a status lands by its category, never by its name:
  to do in the first backlog column, in progress in the first in-progress column, done in the first done column, and a
  status with no category in the first backlog column. A project lacking a column of that kind gets one, as for any
  source.
- **Types by name.** A record may now carry its type's name; the import files it with the project's ticket type of that
  name, ignoring case, else the default type. A Jira Bug filed as a bug marks its origin unknown, since an import knows
  no ticket it was found in. The other sources send no type and file as before.
- **People by email only.** The assignee becomes the developer when their email matches a member's, never by display
  name. Jira hides some emails; that assignee stays unassigned and the body names them. The reporter is named in the
  line back to the issue and maps to nobody: the ticket's reporter is the import, which is what keeps notifications
  and auto plays from starting on it (ADR 0201).
- **Rich text.** Descriptions and comments arrive as Atlassian Document Format and become markdown conservatively:
  paragraphs, headings, lists, checklists with their ticks, quotes, code and links (web and mail only). A mention becomes the name as plain text, so
  nobody here is mentioned, and any other node keeps its text.
- **Files stay links.** Jira serves attachments only to signed-in people, through hosts that differ per site, so the
  first version lists them as links back to Jira instead of copying them.
- **A scan that ends.** The one import runner serves every workspace, and the person chooses the host, so a scan asks
  only for status, assignee and comments, stops and refuses the import as soon as it counts past the framework's
  20,000-ticket cap, and fails when a page's last key is not past the key it asked after, so a site that never moves
  on fails fast instead of holding the runner.
- **Long quotas pause.** The shared REST reader sleeps through a `Retry-After` of up to a minute in place; a longer one
  (Jira's quota resets can be an hour away) returns `RetryAfterError`, so the runner pauses that import alone and the
  others go on.
- **A cursor that is gone.** If the checkpointed issue is moved or deleted during a pause, Jira refuses its key; the
  import then starts over from the first issue, as Asana's does, and the external ids skip what already came in.

`import_run`'s parameter text names the new source and pays for it by shortening the source, from and credential
descriptions; `advertisedBudget` is unchanged.

Later: Jira Server, saved mappings, sprints, custom fields, copying attachments, and Todoist and Planka.
