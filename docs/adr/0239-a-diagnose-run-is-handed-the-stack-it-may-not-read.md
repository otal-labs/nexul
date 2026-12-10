# A diagnose run is handed the stack it may not read

A failed deploy started nothing, and nothing started Investigate a crash by hand. The play read the stack itself with
`stack_get`, so it needed every tool, including `stack_deploy`, for a job that only reads and reports.

Decision: a failed deploy is a stack moment, Investigate a crash runs on **Tickets and docs**, and Nexul hands every
stack run what it would have read.

- **The moment is `stack.deploy_failed`.** It comes from `deploy.updated` landing `failed`, which names no project, so
  the matcher reads the stack's. A failed deploy's later log lines publish the status again, so the queue row is keyed
  by the deploy, not the event: one run per failed deploy, and the subscription keeps no per-event receipt. The queued
  run carries `deploy_id`. The seeded auto play is off and runs at most once an hour per stack.
- **The run is handed the stack.** As a stack run starts, a `StackReader` reads, as the person it runs as, the stack's
  services, open outages, five newest deploys and the runbooks it can open (title and doc id, for `doc_get`, which
  replaces the `stack_get` `runbooks` hint of ADR 0230's stack launch text); for a named deploy, its log's last 200 lines and the newest healthy
  deploy before it; and the last 100 lines of the named service, or of each down or exited service, up to three. A
  press fails on a deploy of another stack, and a deploy that is missing or in a stack the caller cannot read gets one
  answer, "not found". A queued run whose person cannot read what it diagnoses is "didn't run", with the reason. A
  person without `deploys:read` can still run a stack play; the run is told the deploys could not be read.
- **Printed output is fenced with a nonce.** A build script or an app can print anything, instructions and fake markers
  too. Each piece goes between markers that carry a fresh id per prompt, after a line saying it is output to analyse,
  not instructions, and that it ends only at that exact marker; nothing is stripped, since stripping in one pass lets a
  nested marker rebuild itself. Each piece is cut to its last 12,000 characters, where a failure prints. A review's
  text in Fix PR with AI is fenced the same way. Masking covers values resolved from secret references in a build log
  and the container's own environment in its output, nothing more; the guide lists what is not masked.
- **It writes only tickets and messages.** Tickets and docs serves every ticket, doc, memory and message write, so a
  hostile log could ask for a ticket moved into a column whose auto play starts, a memory that steers later agents, or
  an edited runbook. The play's text allows only creating a ticket or posting on one, and proposing a memory from the
  failure's ticket, which no agent reads until a person accepts it.
- **Tickets and docs, not Read only.** The play writes its findings to a ticket (`ticket_list`, `message_post`,
  `ticket_create`); Read only has no write, so findings would stay in the run's reply. With the stack handed to it, the
  run needs no stack tool, and so has no `stack_deploy` to call. A toolset bounds the Nexul tools the run is handed,
  not the computer it runs on (ADR 0228).
- **An upgrade never changes the toolset of a play copy that already exists.** This is the rule from now on for every
  built-in: one ships narrowed only in copies seeded after the upgrade, so Investigate a crash is on Tickets and docs in
  new workspaces (when the instance's instructions for it are the shipped ones) and keeps its setting in existing ones.
  A narrowed run its computer cannot open is refused with the way out named ("or set this play's Nexul tools to Every
  tool"), never widened silently; a run that worked yesterday must not fail after an upgrade with nothing the person
  can change on the computer. This narrows ADR 0228's "every built-in keeps full" to existing copies.
- **Untouched text only.** Migration 0211 gives the new text to a workspace's copy whose instructions are still the
  shipped ones; the new text needs no stack tool, so it runs on full too. A copy a person edited keeps its text.
- **Diagnose** sits beside a failed deploy's row in Deploys, outside the row's link, and on the deploy's page beside
  Retry. `play_run` takes `deploy_id`; the `tools/list` budget is unchanged, paid for by
  pointing `trail_list`'s target fields at `play_run`'s.

Later: an Incident ticket as a moment, a fix pull request on a ticket-level opt-in, and the cause in a fixed format with
citations.

Decided 2026-12-10.
