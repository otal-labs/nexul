# A stack's ownership picks a new crash or error ticket's developer

A crash ticket (ADR 0237), an error-rate or check ticket, and an error tracking ticket (ADR 0226) open with nobody
assigned, so someone has to read the stack and assign it before anyone starts. Nexul knows the stack, the crashed
service and the file of the error's newest app frame; the repository often says who owns that file in CODEOWNERS.

Decision: a stack carries an ownership, `deploy.Ownership`, read by `deploy.Service.AssigneeFor` when one of those
tickets is filed. It is one use-case behind `GET`/`PUT /api/stacks/{id}/ownership`, `stack_update`'s `ownership` and
`stack_get`'s `ownership`. It only sets the developer, as the ticket is filed.

## What it holds

- **An owner, rules and a CODEOWNERS switch**, in `stack_ownership` (migration 0241), one row per stack, people by user
  id so a login change follows them. A rule names a service or a path, never both; at most 50. A path is a CODEOWNERS
  pattern, parsed by the same code as the file. A branch deployment reads its base stack's. An instance stack has none.
- **Order.** The last matching rule, then the last matching CODEOWNERS line's first owner who maps to a member, then
  the owner. A service crash matches service rules; an error matches path rules and CODEOWNERS by its newest app frame,
  tried as the path the app reported and each shorter suffix, the latest matching line winning, since an SDK reports
  `/app/src/x.py` where the repository holds `src/x.py`. Error-rate and check tickets take the owner. Crash reports a bot posts (crash-report/1) belong to a project, not a
  stack, so they take none.
- **Answers to the doc's questions.** Owners attach to stacks, and to services through service rules. A GitHub handle
  maps through the member's linked GitHub sign-in (`user_identities`), never by comparing logins across systems: a
  look-alike Nexul login chose whose agent ran in another feature. A manual rule beats CODEOWNERS, which beats the
  owner: the team's own rule is the deliberate one. A role as owner is not built: a ticket has one developer, and picking
  a person from a role needs a rota, which on-call rotations will bring.

## Trust

- **CODEOWNERS is untrusted.** Anyone who can merge edits it. It is parsed strictly: GitHub's documented rules only, no
  negation or ranges, a line with an owner that is not a GitHub user, team or email skipped, 128 KiB and 2,000 lines or
  the whole file is refused, no shell-out. A line it quotes into a ticket sits in a fenced block, as error tracking's
  event text does. `stack_get` lists only the unmapped owners, never the file's text.
- **The report chooses the file.** A path or CODEOWNERS match is against the file the error's report names, which
  whoever sends to the DSN controls; the ticket says so.
- **Ownership is a suggestion, not a permission.** It grants no access and skips no approval. Everyone it names must be
  able to open the project when it is saved and again when a ticket is filed; someone who can't is passed over, and the
  ticket says so. The ticket's body says why it was assigned.
- **Filing starts nothing.** The developer is set inside `tickets.Create`, so the only event is `ticket.created`,
  whose machine-filed tickets already start no auto play (ADR 0250); there is no `ticket.developer_changed` for the
  developer-set moment to answer. A later move into a stage runs that stage's auto plays as it would for any
  developer, on the owner's computer when one runs on the developer: only `ticket.created` refuses an instance-filed
  ticket, and whether every later moment should is an open question for the owner. A stack has no ownership until a person with `stacks:write` gives it one, so every
  stack files exactly as before the upgrade.

## Reading the file

`CODEOWNERS` is read through the repository's git provider connection at `.github/`, the root or `docs/`, on the
stack's build branch, and kept in memory per repository and branch until a `git.push` to that branch, or to any branch
for a stack on its default branch, which a push does not name. Filing a ticket never calls the git host. A failed read
is kept for ten minutes, so a host outage costs one call per ten minutes, not one per error.

## Cost

`stack_update` grows by its `ownership` parameter. Its descriptions are cut short and one clause went from
`crash_notice_conversation_id`, but master's text had already reached the cap, so `advertisedBudget` rises by 539
characters to 219,881, exactly what the parameter's schema and the new topic in the tools that list topics cost. The cache forgets on restart, so each
file is read once more after one.
