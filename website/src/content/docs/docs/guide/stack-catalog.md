---
title: Catalog and owners
description: See every stack in one table, score each against seven rules, say who owns it, and close a gap across a project.
sidebar:
  order: 6
---

Once you run more than a few [stacks](/docs/guide/stacks-and-deploys/), the questions change: whose is this one, and which have no health check? The catalog answers the second, ownership the first.

## Catalog and scorecards

**Catalog**, in the sidebar under the workspace, is one table of every stack you can read: its owner, repository, last deploy, health, open crash tickets, runbooks and score. Health is **Down** while a service is down or a switched-on check fails, **Degraded** while the error rate is over its rule or a container [runs unhealthy](/docs/guide/stack-health/#unhealthy-containers), and **Up** otherwise. The last deploy reads **Hidden** on a stack whose deploys you may not read.

Filter by name, owner or repository, by project, by health, or by a rule the stack fails, such as **No runbook**. The filters stay in the address, so a filtered view is a link you can share.

The score counts how many of the rules a stack passes, such as `5/7`. Select it to see the ones it misses:

- **Owner**: its [ownership](#ownership) names an owner, a person or a role.
- **Runbook**: at least one [runbook](/docs/guide/outages/#runbooks) is linked that you can open.
- **Health check**: at least one [check](/docs/guide/stack-health/#checks) is switched on.
- **Crash tickets**: [crash tickets](/docs/guide/outages/#crash-tickets) are on.
- **Error-rate rule**: the [error-rate rule](/docs/guide/stack-health/#error-rate) is on.
- **Backups**: the instance's [backups](/docs/guide/backups/) are on, for all stacks at once. Only people who can read the instance's settings are scored on it; everyone else is scored out of six.
- **Status page**: the [status page](/docs/guide/status-page/) of the stack's own project lists it, and the page has an address.

After fixing a rule elsewhere, open the catalog again to see the new score. The rules are fixed and the score has no history.

When a stack starts failing a rule it passed, Nexul sends the event `stack.rule_failing`, for an [automation](/docs/guide/automations/) or a webhook. A stack that never passed it sends none. Agents ask `stack_list` with `scorecard` set to true for each stack's score, and with `failing` set to a rule, such as `runbook`, for only the stacks that fail it.

In the [phone app](/docs/guide/phone-app/), **Catalog** sits at the top of **Deploys**, with the same scores and rules.

## Ownership

A stack can say who its new crash, error-rate, check and [error tracking](/docs/guide/error-tracking/) tickets go to. A stack has no owner until someone sets one, under **Settings → Alerts → Ownership**. It takes `stacks:write`, and everyone it names must be able to open the project. Set any of:

- **Owner**: a member, or a role, who gets the ticket when nothing below names anyone.
- **Rules**: a **Service** rule gives a crashed service's tickets to a member. A **Path** rule gives an exception whose newest frame of your app's own code is in that path, such as `src/api/` or `*.go`. A **Team** rule says who a CODEOWNERS team such as `@acme/web` stands for here. A rule's owner can be a role too. The last rule that matches wins.
- **CODEOWNERS**: with it on, an exception's file is also looked up in the CODEOWNERS of the repository the stack builds from.

The order is: a matching rule, then CODEOWNERS, then the owner. Someone who can no longer open the project is passed over, and the ticket says so. With nobody named, the ticket is filed unassigned. The ticket's body ends with why it was assigned, such as `Developer alice, from this stack's ownership: the rule for service web.`

Ownership only picks who is asked first: it grants no access. Filing the ticket starts no auto play. A later move into a stage runs that stage's auto plays as it would for any developer. A path or CODEOWNERS match rests on the file the error's report names, so whoever sent the report chose it.

### A role takes turns

A role has a weekly rota: the people who hold it and can open the project take a week each, in the order their accounts were made, and the turn passes on Monday at 00:00 UTC. The settings show who has it this week. Give a role or take it away to change who is on the rota, which can also move whose week it is. When nobody on the rota can open the project, the ticket moves on to the next owner.

### How CODEOWNERS is read

- Nexul looks at `.github/`, the root and `docs/`, on the stack's branch. The last line that matches wins, and its first owner who maps to a member gets the ticket.
- An owner maps to a member only through a GitHub account that member linked to sign in, never because a login looks the same. A team maps only through a **Team** rule, and an email address maps to nobody. The settings list the file's rules with each owner's member, or **unmapped**.
- The file is read once, and again only after a push to that branch. A file over 128 KiB or 2,000 lines is not used, and a line GitHub would skip is skipped here too. When GitHub can't be reached, the ticket falls back to the owner and Nexul asks again ten minutes later.

Agents set ownership with `stack_update` and its `ownership` field, whose `rules` replaces the whole list and whose `owner_role` and rule `role` take a role's id. `stack_get` shows it under `ownership`, and the unmapped owners under `codeowners_unmapped`.

## Campaigns

A campaign closes one gap across a project. In the catalog, pick a **project** and a rule its stacks fail, such as **No runbook**, and switch **Campaign** on. It takes permission to change stacks and to write tickets.

Each stack in the project failing that rule then gets one ticket saying what is missing and how to add it, assigned to whoever its [ownership](#ownership) names. While the campaign is on, a stack that starts failing the rule gets one too, unless its last is still open. Pick a play and the tickets name it as the way to fix the gap; a person still presses it.

- A stack gets a ticket only if everyone who reads the project's tickets can open the stack. The card says how many of the stacks you can see are left out for that. In a workspace of more than 200 people a campaign files nothing.
- A ticket doesn't close by itself once its stack passes, and the tickets start no [auto play](/docs/guide/auto-plays/) waiting for **Ticket created**.
- A stack created while a campaign is on gets no ticket for what it never had, until the campaign is switched on again.
- Backups have no campaign: they are one switch for the whole instance.

Switching the campaign off files no more tickets and leaves the ones it filed. Agents use `campaign_update`.
