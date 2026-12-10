# A stack's scorecard is derived from its records, and the catalog lists it

A team with many stacks cannot see which ones lack an owner, a runbook, a health check or alerts until an incident
finds the gap. Every one of those is already a record Nexul holds: an owner (ADR 0276), runbooks, checks (ADR 0240),
the crash-ticket switch, the error-rate rule, the instance's backups (ADR 0229) and status page listings.

Decision: a stack is scored on seven fixed pass-or-fail rules, read in one SQL statement (`ListStackCatalog`) from those
records each time it is asked. Nothing is stored: no score, no rule state, no migration. `deploy.Service.Catalog` is the
one use-case behind `GET /api/stacks/catalog` and `stack_list`'s `scorecard` and `failing`.

## The rules

| Rule | Passes when |
| --- | --- |
| `owner` | the stack's ownership names an owner |
| `runbook` | at least one runbook doc is linked |
| `health_check` | at least one check is switched on; a check that is off proves nothing |
| `crash_tickets` | the crash-ticket switch is on |
| `error_rate` | the error-rate rule is on |
| `backups` | the instance's backups are on; they cover every stack's records at once |
| `status_page` | a status page lists the stack |

The score is the count passed out of seven. Rules are not weighted: a weight is a team's opinion, and custom rules are
later work.

## The catalog

One row per base stack the caller reads: owner, repository, last deploy, health, open crash tickets, runbooks and the
scorecard. Health is down while a service is down or an enabled check fails, degraded while the error rate is over its
rule, and up otherwise. The list is narrowed by access in SQL exactly as every stack list is (ADR 0140), then the facts
are read for those ids only: two statements for any number of stacks. Search, project, health and failing-rule filters
run in the browser over that one answer, and live in the URL so a filtered view is a link.

## Answers to the doc's questions

- **Who owns a stack.** A person, the owner ADR 0276 already gives a stack. A role or a project is not an owner.
- **Which rules first.** The seven above, each a record that exists today.
- **Schedule or events.** Neither: a rule is read when asked, so it is never stale and nothing runs in the background.
- **A ticket per failing stack.** Campaigns are not built; `stack_list` with `failing` gives an agent the list a
  campaign would start from.

## Left out

- **A "rule newly failing" event.** "Newly" needs the previous state stored, which this decision refuses; it comes with
  score history, if that is ever built.
- Campaigns, custom rules and score history, the doc's later items.

## Cost

`stack_list`'s description and its `failing` parameter add 44 characters to the advertised MCP text; the budget in
`internal/mcp/surface_test.go` rises by exactly that, after its description was shortened to pay for the rest.
