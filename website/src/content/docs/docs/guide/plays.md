---
title: Plays
description: What a play is, your first run in five steps, and where to read about writing plays, auto plays and pipelines.
sidebar:
  order: 10
---

A play is a button that starts an agent on a piece of work, such as **Fix with AI** on a ticket. The agent runs on your own paired computer, with your permissions and your own agent sign-in, and its conversation lands in the ticket's or doc's thread.

## Your first run

1. [Add a computer](/docs/guide/paired-computers/#add-a-computer) and [set it up](/docs/guide/computer-setup/). Every play needs one, with a copy of the project's repository on it. If it has none, [**Add**](/docs/guide/paired-computers/#defaults-and-each-project) clones it there. For plays that run while your laptop is shut, pair [a server](/docs/guide/agent-server/) too.
2. Open a ticket that says what to build and move it to an **In progress** column. That is where **Fix with AI** shows its button.
3. Press **Fix with AI**. The dialog names the computer it will run on, or says what is missing. Press **Run**.
4. Watch it under **Trail** on the ticket. If it has a question, a card asks you; answer there and it carries on. The stop square beside the button ends it.
5. When it is done, its pull request is linked on the ticket and the card sits in your review column. Nothing is merged for you unless a [memory](/docs/guide/memories/) of the project tells the agent to.

Seeing plays takes `plays:read` and pressing them `plays:run`; [who can do what](/docs/guide/writing-plays/#who-can-do-what) lists the rest.

## Where to read on

- **[Run and follow plays](/docs/guide/running-plays/)**: start one, answer it, steer it, stop it. <a id="run-a-play"></a><a id="run-on-a-chosen-computer"></a>[Run a play](/docs/guide/running-plays/#run-a-play), <a id="several-attempts-at-a-ticket"></a>[several attempts at a ticket](/docs/guide/running-plays/#several-attempts-at-a-ticket), <a id="assign-a-ticket-to-an-agent"></a>[assign a ticket to an agent](/docs/guide/running-plays/#assign-a-ticket-to-an-agent), <a id="follow-a-run"></a>[follow a run](/docs/guide/running-plays/#follow-a-run), <a id="ask-before-a-risky-call"></a>[ask before a risky call](/docs/guide/running-plays/#ask-before-a-risky-call), <a id="on-the-phone"></a>[on the phone](/docs/guide/running-plays/#on-the-phone).
- **[The built-in plays](/docs/guide/built-in-plays/)**: what each one that ships with Nexul does. <a id="the-built-in-plays"></a><a id="the-interview-play"></a><a id="the-draft-interview-play"></a>[The list](/docs/guide/built-in-plays/), <a id="the-test-with-ai-play"></a>[build and test a ticket](/docs/guide/built-in-plays/#build-and-test-a-ticket), <a id="review-with-ai"></a>[review with AI](/docs/guide/built-in-plays/#review-with-ai), <a id="fix-a-pull-request"></a>[fix a pull request](/docs/guide/built-in-plays/#fix-a-pull-request), <a id="heal-a-failing-test"></a>[heal a failing test](/docs/guide/built-in-plays/#heal-a-failing-test), <a id="plan-tests"></a>[plan tests](/docs/guide/built-in-plays/#plan-tests), <a id="triage-new-tickets"></a>[triage new tickets](/docs/guide/built-in-plays/#triage-new-tickets), <a id="investigate-a-crash"></a>[investigate a crash](/docs/guide/built-in-plays/#investigate-a-crash), <a id="the-decisions-check"></a>[the decisions check](/docs/guide/built-in-plays/#the-decisions-check).
- **[Write and test plays](/docs/guide/writing-plays/)**: change what a play does and check that it still works. <a id="create-or-change-a-play"></a><a id="configure-a-play"></a>[Create or change a play](/docs/guide/writing-plays/#create-or-change-a-play), <a id="inputs"></a>[inputs](/docs/guide/writing-plays/#inputs), <a id="history"></a>[history](/docs/guide/writing-plays/#history), <a id="evals"></a>[evals](/docs/guide/writing-plays/#evals), <a id="who-can-do-what"></a><a id="permissions"></a>[who can do what](/docs/guide/writing-plays/#who-can-do-what).
- **[Auto plays](/docs/guide/auto-plays/)**: let a play start by itself, within limits. <a id="auto-plays"></a>[Turn one on](/docs/guide/auto-plays/#turn-one-on), <a id="the-flows-auto-plays"></a>[the flow's auto plays](/docs/guide/auto-plays/#the-flows-auto-plays), <a id="on-a-schedule"></a>[on a schedule](/docs/guide/auto-plays/#on-a-schedule), <a id="one-at-a-time"></a>[one at a time](/docs/guide/auto-plays/#one-at-a-time), <a id="limits-on-automatic-runs"></a>[limits on automatic runs](/docs/guide/auto-plays/#limits-on-automatic-runs), <a id="test-an-auto-play"></a>[test an auto play](/docs/guide/auto-plays/#test-an-auto-play), <a id="run-as-a-person"></a>[run as a person](/docs/guide/auto-plays/#run-as-a-person).
- **[Pipelines and split goals](/docs/guide/pipelines/)**: several plays on one ticket with approvals between them, or one big ticket in pieces. <a id="pipelines"></a>[Pipelines](/docs/guide/pipelines/#pipelines), <a id="split-a-goal"></a>[split a goal](/docs/guide/pipelines/#split-a-goal), <a id="run-a-goals-pieces"></a>[run a goal's pieces](/docs/guide/pipelines/#run-a-goals-pieces).
- **[Secrets in trails](/docs/guide/secrets-in-trails/)**: what is masked in what an agent printed, and what isn't. <a id="secrets-in-a-trail"></a>[What it masks](/docs/guide/secrets-in-trails/#what-it-masks).
