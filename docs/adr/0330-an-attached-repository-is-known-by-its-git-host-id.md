# An attached repository is known by its git host id, and a rename rewrites every row that names it

Builds on ADR 0039, where a repository belongs to one project.

A repository is attached to a project by owner/name, and that pair is copied into many rows: the attachment itself,
stacks' build source, ticket pull request and branch links, review records, issue sync, secret scans, the docs mirror,
CI reports, computers' checkouts and queued runs. Every one of them, and every webhook consumer, matches by that name.
GitHub keeps a repository's webhook through a rename or a transfer, so the next delivery arrives under a name nothing
stores, and pushes, pull requests and ticket links silently stop matching.

Decision:

- **The attachment stores the git host's repository id** (`project_repos.github_id`, migration 0289), unique when
  set. Attaching reads it from the host, and a delivery fills it on an attachment that has none. The boot pass that
  already checks each attached repository's webhook first asks the host for the repository by its stored name: the
  host answers an old name with the repository it became, so one renamed before its id was stored, with no delivery
  since, takes its id and follows the new name. A read that fails changes nothing.
- **Every webhook delivery is matched by id first, then by owner/name**, before anything is published: the receiver
  calls the workspace use-case `MatchDeliveredRepo`. Found by id under another owner/name means a rename or a
  transfer, and the stored name follows. Not found by id, the attachment is looked up by the former owner/name a
  `repository` rename or transfer delivery carries in `changes` (else by the delivered name), takes the id, then follows. The receiver subscribes to `repository` deliveries so a rename is seen at
  once, but any later delivery heals it as well, so a missed one costs nothing.
- **A rename rewrites every row that names the repository in one transaction** (`queries/repo_renames.sql`), not
  through an event per domain: the attachment's own rows key on its name and must move with it, and one transaction
  leaves no moment where half the instance uses each name. A storage test fails when a new column that names a
  repository is not rewritten there.
- **Names compare without case, as GitHub's do.** Attaching a case twin of an attached repository is a conflict, and a
  delivery whose name differs only in case renames the stored one to GitHub's spelling.
- **When the new name is attached on its own as well, both are kept** and the delivery goes through, logged: failing
  every delivery would not let a person pick which one stays.

Consequences: downstream consumers keep matching by owner/name and need no change. A table that copies a repository's
name has to add its statement to `repo_renames.sql`. A repository deleted and recreated under the same name has a new
id, and keeps matching by name until someone detaches the old attachment. Each boot costs one more host call per attached repository.

Decided: 2026-12-21
