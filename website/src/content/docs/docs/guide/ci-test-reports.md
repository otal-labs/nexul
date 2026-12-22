---
title: CI test reports
description: Send your CI's test results to Nexul so a ticket shows what passed, failed and was skipped on its pull request's commit.
sidebar:
  order: 11
---

A check on a pull request says passing or failing, not what ran. With CI test reports on, your CI sends a test report after each suite runs, and the ticket's **Evidence** list shows the suite with its counts (passed, failed, skipped, pending), the failed tests with their messages, and a link to the run. A suite that skipped every test shows with an amber mark instead of a green one.

Reports are in [CTRF](https://ctrf.io), a JSON format the reporters for Playwright, Vitest, Jest, Go and most other test runners can write.

## Turn it on

In the project's **Settings → Repositories**, turn on **Take test reports from CI**. Nexul shows a token once: store it as a secret in your CI, such as `NEXUL_CI_TOKEN`. You need to be able to change the project's settings, and you have to do this in the web app, signed in as yourself; an agent's token or an app can't turn it on.

One token serves every repository of the project. Turning the switch off revokes it, so a token that leaked stops working once you turn it off; on again gives a new one.

## Send a report

`POST /api/ci-reports` with the token as a bearer token and the report as the body. The query names what the report is about:

| Field | |
|---|---|
| `repository` | The repository as `owner/name`. Required. |
| `commit` | The full SHA of the commit the tests ran on. Required. On a pull request, use its head commit, not the merge commit CI checks out. |
| `branch` | The branch, optional. A ticket with the branch linked shows the report even before it has a pull request. |
| `suite` | A name for the suite, such as `unit` or `e2e`, optional; the report's tool name otherwise. |
| `run_url` | A link to the CI run, optional. The ticket shows its host beside it. |

Where a report lands and the link it shows come from the query alone, never from the report's own `results.environment`. The report file is written by the tests, and a pull request can change its tests, so a field in it could point the report at another ticket or the link at another site. The query comes from your workflow, which the pull request runs but cannot rewrite unseen.

In GitHub Actions, after a step that writes `ctrf-report.json`:

```yaml
- name: Send test report to Nexul
  if: always()
  run: |
    curl --fail-with-body -sS -X POST "https://nexul.example.com/api/ci-reports" \
      -H "Authorization: Bearer $NEXUL_CI_TOKEN" -H "Content-Type: application/json" \
      --data-binary @ctrf-report.json \
      --url-query "repository=$REPOSITORY" --url-query "commit=$COMMIT" --url-query "branch=$BRANCH" \
      --url-query "suite=unit" --url-query "run_url=$RUN_URL"
  env:
    NEXUL_CI_TOKEN: ${{ secrets.NEXUL_CI_TOKEN }}
    REPOSITORY: ${{ github.repository }}
    COMMIT: ${{ github.event.pull_request.head.sha || github.sha }}
    BRANCH: ${{ github.head_ref || github.ref_name }}
    RUN_URL: ${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}
```

The values go through `env` rather than straight into the script, since a branch name is whoever opened the pull request's text. A pull request from a fork gets no secrets, so its runs send nothing.

The answer names the report and how many tickets show it: `{"id": "…", "tickets": 1}`. A refused report answers with the reason and stores nothing.

## What Nexul keeps

- Each report's counts and its run's duration, and up to 50 failed tests, each with its name (up to 300 characters) and message (up to 1,000). Passing tests, traces, logs and attachments are never kept, so leave stdout and attachments out of the file to keep it small.
- A report is at most 10 MiB. A project takes up to two reports a second, and the server reads two at a time; a report sent while it is busy waits a few seconds, then gets `429` to send again.
- A later report for the same repository, commit and suite replaces the earlier one. A project keeps its newest 500 reports, and deleting the project deletes them.

## On the ticket

Under **Evidence**, a ticket shows each suite's newest report on one of its open pull requests' head commits, or on a branch linked to it. A report from before the newest push greys out and says **older commit**. It updates live when a report arrives.

A report only shows. It never makes a ticket **proven**, never moves it and notifies nobody: the pull request's checks are still what proves CI passed. Test names and messages come from code anyone opening a pull request can write, so they show as plain text, never formatted, with direction overrides and zero-width characters taken out. Agents read the reports as `reports` in `evidence` on `ticket_get`, each with its first five failed tests and `more_failed` counting the rest.

## Flaky tests

Nexul tracks every test that has failed in a project's reports, on each branch apart. Each later report of its suite on that branch adds a result: failed when the report lists it as failed, passed when it lists it as passed. A test the report doesn't list, skipped, or left out past its 50 kept failures gets no result. A rerun on the same commit counts too. Because branches are kept apart, a test that fails on every run of a feature branch is a real failure there, whatever main reports in between. A report sent without `branch` keeps no flake record.

A failed test on the ticket then shows how often it flipped between pass and fail over its last 30 results, such as **33% flips over 7 runs**. It's marked **Flaky** when it passed and failed on the same commit, or flipped three times or more. The mark only shows: nothing is skipped, the ticket doesn't move, and Nexul publishes `ticket.test_flaky_marked` once when a test becomes flaky, for an automation to act on. History starts from the first report after your instance updates.

Agents read it as `flakiness` on each failed test in `ticket_get`'s `evidence`. `GET /api/projects/{id}/ci-tests?repository=acme/app&branch=main&suite=unit&name=…` returns one test's results in order, for anyone who can read the project's tickets. A project keeps the 2,000 tests it ran most recently.

## Label why a test failed

A failed test result on a ticket can say why it failed: **Product bug**, **Flaky**, **Environment** (a service or machine the tests need was down), **Test data** (a fixture or expectation is wrong) or **Infra** (CI itself broke). Only a product bug, or no label, sends the ticket back to its developer; any other label records the fail and leaves the ticket where it is, and starts no auto play that waits for a failed test.

- Under **Evidence**, each failed result has a label picker. Changing it overrides whatever was there; labelling the newest fail **Product bug** moves the ticket back to In progress.
- A label you set in the web or phone app is yours: an agent, a token or an automation can label a result nobody labelled and change a label no person set, but not yours. Only a person signed in to the web or phone app can change it.
- The **Classify the failure** play, on a ticket in a Testing column, reads the ticket's CI reports, the flakiness of each failed test and its test history, and records a fail with one label and its reason. It runs only when you press it. It follows a label a person set on an earlier fail of the same test, so correcting a label teaches the next run. It hasn't been tried on many real failures yet, so check its first labels. See [Plays](/docs/guide/plays/).
- Agents label with `classification` on `ticket_test_report`, or relabel a result with outcome `label` and its `result_id`. A labelled fail needs no screenshot. A screenshot a result does name must be an image attached to that ticket (`attachment_create` with `ticket_id`); any other id is refused.

Duplicate matching by error text and quarantining a flaky test come later.

The phone app shows the reports under the ticket's **Evidence** too. The board doesn't show them yet, on either.
