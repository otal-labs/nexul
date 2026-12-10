# A stack's scorecard is derived from its records, and the catalog lists it

A team with many stacks cannot see which ones lack an owner, a runbook, a health check or alerts until an incident
finds the gap. Every one of those is already a record Nexul holds: an owner (ADR 0276), runbooks, checks (ADR 0240),
the crash-ticket switch, the error-rate rule, the instance's backups (ADR 0229) and status page listings.

Decision: a stack is scored on seven fixed pass-or-fail rules, read in one SQL statement (`ListStackCatalog`) from those
records each time it is asked. Nothing is stored: no score, no rule state, no migration. `deploy.Service.Catalog` is the
one use-case behind `GET /api/stacks/catalog` and `stack_list`'s `scorecard` and `failing`. Built in part: see Left out.

## The rules

| Rule | Passes when |
| --- | --- |
| `owner` | the stack's ownership names an owner |
| `runbook` | at least one runbook doc is linked that is live, in the stack's project and one the caller may open |
| `health_check` | at least one check is switched on; a check that is off proves nothing |
| `crash_tickets` | the crash-ticket switch is on |
| `error_rate` | the error-rate rule is on |
| `backups` | the instance's backups are on; they cover every stack's records at once |
| `status_page` | the stack's own project's status page lists it and has an address |

The score is the count passed out of the rules the caller is scored on. Rules are not weighted: a weight is a team's
opinion, and custom rules are later work.

## What a caller learns

- **Runbooks** count as a stack's own runbooks do (ADR 0230): the store returns the linked live docs, and the use-case
  keeps only those the caller may open, asking doc access once per project, never once per stack. A doc they can't
  open neither counts nor passes the rule.
- **Backups** are instance settings, which take `instance:read` to read. A caller without it is scored on six rules:
  the backups rule is left out of the total and the failing list, and filtering by it lists nothing.

## The catalog

One row per base stack the caller reads: owner, repository, last deploy, health, open crash tickets, runbooks and the
scorecard. Health is down while a service is down or an enabled check fails, degraded while the error rate is over its
rule, and up otherwise. The list is narrowed by access in SQL exactly as every stack list is (ADR 0140), then the facts
are read for those ids only: one more statement for any number of stacks.

This departs from the project rule that lists page and filter in SQL: the `failing` filter runs in Go over the scored
list, the web's search, project and health filters run in the browser over the one answer, and nothing is paged. The
base stack list it builds on is unpaged already. Paging and filtering both in SQL is a follow-up ticket.

`stack_list` carries scorecards only when asked (`scorecard: true`, implied by `failing`), so a plain call costs what it
did, the same statements and no more text per stack; `TestStatements_StackRulesCostTheSameAtAnyLength` holds both.

Fresh on the server, not on an open page: each read scores from the records as they stand, but an open Catalog page
keeps what it read until it is opened again or reloaded, or a stack list is refetched (the app has no focus refetch). The frames that change a rule (an owner, a
runbook, a check, an alert switch) refetch only that one stack. The guide says so.

## Answers to the doc's questions

- **Who owns a stack.** A person, the owner ADR 0276 already gives a stack. A role or a project is not an owner.
- **Which rules first.** The seven above, each a record that exists today.
- **Schedule or events.** Neither: a rule is read when asked, so the server's answer is never stale and nothing runs in
  the background.
- **A ticket per failing stack.** Campaigns are not built; `stack_list` with `failing` gives an agent the list a
  campaign would start from.

## Left out

This is a part of the doc's first version:

- **A score column on a web Stacks list.** The web has no stack list page; the score lives on the Catalog page.
- **A "rule newly failing" event**, which the doc lists as a surface. "Newly" needs the previous state stored, which this
  decision refuses.
- Campaigns, custom rules and score history, the doc's later items.

## Cost

`stack_list`'s `scorecard` and `failing` parameters add 99 characters to the advertised MCP text after its description
was shortened to pay for the rest; the budget in `internal/mcp/surface_test.go` rises by exactly that, from 220,616 to
220,715.
