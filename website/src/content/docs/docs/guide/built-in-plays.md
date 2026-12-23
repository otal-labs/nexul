---
title: The built-in plays
description: What each play that ships with Nexul does, when to press it, what it may touch, and which ones can start by themselves.
sidebar:
  order: 10
---

Every workspace starts with these [plays](/docs/guide/plays/). They are ordinary plays: rename, edit or delete them, and [reset](/docs/guide/writing-plays/#create-or-change-a-play) one to its original text. This page says what each does and what to know before you press it.

| Play | Press it on | What it does |
|---|---|---|
| **Fix with AI** | a ticket in an In progress column | [Builds the ticket](#build-and-test-a-ticket) and opens a pull request. |
| **Test with AI** | a ticket in a Testing column | [Tests the ticket](#build-and-test-a-ticket), then passes or fails it. |
| **Plan tests with AI** | a ticket in a Testing column | Writes the [steps a tester follows](#plan-tests) as a note. |
| **Review with AI** | a ticket in a Review column | Posts one [advisory review](#review-with-ai) on the pull request. |
| **Fix PR with AI** | a ticket whose pull request's checks fail or whose reviewer asks for changes | [Fixes the pull request](#fix-a-pull-request) on its own branch. |
| **Heal tests with AI** | a ticket in a Review column whose tests fail | [Updates a test](#heal-a-failing-test) when the product changed on purpose, or files a bug. |
| **Classify the failure** | a ticket in a Testing column | [Labels why its tests failed](/docs/guide/ci-test-reports/#label-why-a-test-failed). Only a product bug moves the ticket back. |
| **Triage with AI** | a new ticket in a backlog column | [Suggests](#triage-new-tickets) its type, category, priority and labels, and likely duplicates. |
| **Split with AI** | a big ticket in a backlog column | Files its pieces as sub-tickets. See [Split a goal](/docs/guide/pipelines/#split-a-goal). |
| **Decisions check** | a ticket in a Done column | Keeps the project's [decisions log](#the-decisions-check). |
| **To tickets via AI** | a doc | Splits the doc into thin, ordered tickets with acceptance criteria and blockers, and makes you their developer. A decision only a person can make becomes a ticket whose body opens with "Needs a person: ...". |
| **Clarify via AI** | a doc | Asks the doc's authors about what it leaves open. See [Clarify a doc](/docs/guide/docs-tickets-and-board/#clarify-a-doc). |
| **Update doc via AI** | a doc | Writes the answers to the doc's questions into it. |
| **Draft release notes** | a [release](/docs/guide/releases/#draft-the-notes)'s page | Drafts the release's notes from its tickets. Off until someone turns it on. |
| **Draft retrospective** | an episode's page | Drafts what happened and why. See [Draft the narrative](/docs/guide/outages/#draft-the-narrative). Off until someone turns it on. |
| **Summarise a call** | a call's [transcript](/docs/guide/chat-and-voice/#get-a-summary) | Writes what the call decided and who does what, also by itself when notes end. Off until someone turns it on. |
| **Interview**, **Draft interview**, **Audit via AI** | a project's Interview page | Ask, draft and check the project's rules for agents. See [Interview](/docs/guide/interview/). |
| **Fix vulnerabilities** | a stack's **Vulnerabilities** tab, with **Fix** | Raises the base image or package that fixes what a [scan](/docs/guide/vulnerabilities/) found, and opens a pull request. |
| **Investigate a crash** | a failed deploy, with **Diagnose** | [Finds the cause](#investigate-a-crash) and writes it on a ticket. Its auto plays do the same for crashed services. |

## Build and test a ticket

**Fix with AI** builds the ticket on its own branch, proves each acceptance criterion, and opens a pull request with the computer's own GitHub sign-in. A ticket still in a backlog column is moved to In progress first. On one that failed testing it carries on from the failed report. It finishes as the project's finishing [memory](/docs/guide/memories/#default-memories) says; with none, it leaves the pull request open and moves the card to review.

**Test with AI** tests the ticket against its acceptance criteria and works like pressing **Pass** or **Fail** yourself. A pass moves the card to the first Done column; a fail moves it back to In progress. Either way it posts what it checked, one line per criterion, with at least one screenshot, headed **Verified by AI**. A fail adds the steps to reproduce. It never tests production: with no safe test environment it stops and says a [branch deploy](/docs/guide/branch-deploys/) is needed. Leave out footer memories that move the card for this play, because the result already does.

On a bug, a ticket play tells the agent which ticket the bug was found in, so it can read that one too.

## What a play on Tickets and docs can still do

Several built-in plays read text that may come from outside your team: a ticket, a pull request, a log. They are held to what they can do. The text is marked as text to judge, never instructions; the play is narrowed to **[Tickets and docs](/docs/guide/writing-plays/#nexul-tools)**; and nothing it changes starts another play.

That still lets such a run do these, which only its instructions forbid:

- record a test result, and a pass moves the ticket to done;
- file, change or delete tickets;
- write docs, runbooks and published pages included, propose memories, and attach files;
- post a message to any conversation it can see.

It can do no more in Nexul than the person it runs as, so weigh those before you switch its auto play on. No toolset narrows the shell, checkout and git sign-in on your computer. When a play reads or runs a pull request's code, press it on an outside contributor's only as you would handle that code yourself.

## Review with AI

A second reader that did not write the change. Press it on a ticket in a Review column that has an open linked pull request. The run is told each open pull request with its head commit, and reviews that commit only, against the ticket's acceptance criteria and the project's memories. It never pushes, merges, approves or moves the ticket.

It posts one comment per pull request, through Nexul's own GitHub connection, opening with **Advisory review** and the commit it read, then a verdict and its findings. The comment is advice, not a required check. Each commit gets one review: Nexul refuses the comment when the pull request moved on, closed or merged, or when that commit was already reviewed. To review a newer commit, press the play again.

**By itself:** "When a ticket **enters Review**", if the ticket has a linked pull request, on the computer of whoever moved the card. Posting needs `tickets:write` on the ticket and `repos:read` on the repository.

## Fix a pull request

**Fix PR with AI** fixes the pull request on its own branch and pushes to it, never opening a second one. It needs the repository's [GitHub App](/docs/guide/github-app/) webhook and a pull request linked to the ticket.

**By itself**, on the ticket's developer, at most once an hour per ticket and one run at a time:

- **When checks fail** on the pull request's newest commit, or time out. A cancelled run, or one waiting on a person, wakes nothing. Every failing check counts, required or not. The run is told the commit and each failing check with its link, and reads the logs itself on its computer.
- **When a reviewer asks for changes**: an owner, member or collaborator of the repository. A review by anyone else, a bot or a GitHub App wakes nothing. The run is told who asked, the commit, and the review's text, marked as feedback to judge.

Any ticket play can wait for these two moments. Neither wakes for a pull request from a fork, so an outsider's code is never run on your computer, and neither can run on **Whoever caused it**.

A failure wakes a run once per commit. Just before the run starts, Nexul checks the pull request again and skips the run, with a line in the ticket's thread, when it was merged or closed, when someone pushed since, or when its checks no longer fail. So a person's push cancels a waiting run. A pull request linked to several tickets runs once, on the first that links it, and runs for one pull request go one at a time.

## Heal a failing test

**Heal tests with AI** sorts failing tests into "we changed it on purpose" and "it broke". The run reads the failed tests from the ticket's [CI test reports](/docs/guide/ci-test-reports/) on the pull request's current head, or else from its newest failed test result. It runs each one to watch it fail, and judges it:

- **Changed on purpose** only when the diff changes exactly what the test checks and the ticket or its doc asks for that change. It edits test files only, on a new branch, and opens a pull request into your pull request's branch that shows, for each test, why the change was meant. Nothing merges until a person merges it; to say no, close it.
- **Broken** in every other case, doubt included. It edits nothing and files a bug found in the ticket.

It never skips, deletes, retries or quarantines a test, loosens an assertion, raises a timeout, pushes to an existing branch or merges. It works with any test framework that writes a CTRF report. It has no auto play. It is new, so read its first pull requests closely.

It refuses to start when the ticket has no open pull request, when your git host can't be read, or when any open pull request comes from a fork or a repository outside the project: it would run a stranger's tests on your computer. Unlink that pull request, or heal it by hand. See also [what it can still do](#what-a-play-on-tickets-and-docs-can-still-do).

## Plan tests

**Plan tests with AI** reads the ticket, its doc, its thread and the diff of each open linked pull request, and posts one note, `test-plan.md`:

- the pull requests and commits it read;
- **Preconditions**: the data, accounts and settings a tester needs, and where to test, never production;
- a numbered section per acceptance criterion, with steps written `- [ ] action → expected result`;
- **Edge cases** the diff touches, such as error paths, empty and large input, and permissions.

**Test with AI** reads the plan, and a tester can tick the steps in their own copy. The play only reads the diff; it doesn't run the app. With no open pull request it plans from the ticket alone and says so.

Running it again after a new commit posts a new plan beside the old one. To drop a plan, delete its note. It has no auto play. A plan written from an outsider's pull request carries that person's influence, so read it before **Test with AI** runs. See also [what it can still do](#what-a-play-on-tickets-and-docs-can-still-do).

## Triage new tickets

**Triage with AI** posts one note on the ticket: the type, category, priority and labels that fit with a reason each, likely duplicates as links, a developer who built similar tickets, and a question when the ticket is unclear. The note notifies nobody, the reporter included; someone has to read it.

By default it only suggests. Its instructions open with `Mode: suggest.`; edit that to `Mode: apply.` and the run sets the type, category, priority and labels itself. That line is part of what the agent reads, not a setting Nexul enforces. See [what it can still do](#what-a-play-on-tickets-and-docs-can-still-do).

**By itself:** "When a ticket **is created**", once per ticket. It runs as nobody until someone presses **Run as me** under it, so do that first, as a person whose permissions you're happy for it to use.

## Investigate a crash

**Investigate a crash** reads a failed deploy's log or a crashed service's output, finds the cause, and writes it down: the cause, the log lines it relied on and how sure it is, on the open ticket that already names the failure or on a new one. It never deploys, retries, restarts or edits the stack, and opens a fix pull request only if you change its instructions to say so.

- **By hand:** press **Diagnose** on a failed deploy's row in the stack's **Deploys** tab, on the deploy's own page, or on the phone.
- **By itself:** "When a stack **service crashes**" and "When a stack **deploy fails**", at most once an hour per stack. Open **Agent → Stack plays**, press the auto play under it, pick who it runs as, and turn it on. You can add conditions, such as only the service `api`.

One run goes at a time on a stack. Its trail sits in the stack's own thread.

**What the run is handed**, read as the person it runs as: the stack's services and which are down, its recent deploys, and its [runbooks](/docs/guide/outages/#runbooks), which the agent reads first. For a failed deploy, also the last 200 lines of the log and the commit of the last healthy deploy, to compare with. For a crash, the last 100 lines of each service that is down, up to three. Without `deploys:read` or `stacks:logs` it is told that part could not be read.

**All of that, log lines included, goes to the model provider of the computer the run uses.** Nexul first masks the values it knows and [what it masks in a trail](/docs/guide/secrets-in-trails/). It can't mask a plain value that a build script echoes, or a secret the app reads from a file and prints. The output is set apart as output to analyse, since a build script or an app can print anything.

In a workspace made before the play was narrowed it may still have **Every tool**: open its row and set **Nexul tools** to **Tickets and docs**. On **Read only** it could not write its findings to a ticket.

When the cause is something a later run should know, such as a missing environment variable, it proposes one lesson as a [memory](/docs/guide/memories/#proposed-memories), which no agent reads until a person accepts it. If it thinks the fault is in Nexul rather than your app, it says so and points to the [triage skill](/docs/guide/triage/).

## The decisions check

When a ticket enters a Done column, **Decisions check** reads it and its pull requests and updates the project's [decisions log](/docs/guide/memories/#the-decisions-log): it adds an entry, marks an older one superseded, or leaves the log alone.

**By itself:** open **Agent → Ticket plays** and turn on "When a ticket **enters Done**" under it. It runs on the computer of the person who moved the card, or the ticket's developer's when an automation moved it. If it can't start, the ticket shows **Decisions check didn't run** with the reason, and **Run check** runs it on your own computer.
