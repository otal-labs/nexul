---
title: Automations
description: Run your own TypeScript when something happens in a workspace, such as moving a ticket when its pull request merges.
sidebar:
  order: 12
---

An automation is code that runs when an event happens: a ticket is created, a pull request opens, a deploy fails. There's no rule builder. You write a handler in TypeScript against the Nexul SDK, push it, and Nexul runs it.

Each automation belongs to one workspace. It hears that workspace's events, plus instance-wide ones such as runners and DNS, as far as whoever created it may read what each event is about: an automation you make hears nothing of a project you can't open, and goes quiet about one you lose. A pull request's events need its repository: reading a ticket it is linked to is not enough. The built-in ones have no creator and hear the whole workspace. You switch and configure it on that workspace's **Automations** page. It never hears a direct message or a private channel.

## Which ones need you

An automation is **failing** when it is on and its last run failed or crashed; its row shows that run's error in place of its description. It **needs attention** when it is on and something waits on a person: the account that made it is not active, a required setting is empty, its host is offline, its token was revoked, or a pushed version waits to be merged. The row names the most urgent of these. **All**, **Failing**, **Needs attention** and **Off** above the list count each kind and narrow the list to it, and the list keeps the most urgent first: failing, then needs attention, then on, then off. Each row also shows when the automation last ran and how many of its runs in the last seven days failed; hover its mark for the last run's error in full.

An automation's own page names the same problems under its title, each one a link to where it is fixed: a failed run to **Runs**, empty settings and a revoked token to **Settings**, a waiting version to **Versions**, an offline host to the **Hosts** tab. **Runs** lists the newest 50 runs by day, and **Failures** there lists the newest 50 failed or crashed ones; runs are kept 30 days. **Settings** holds its configuration, the host it runs on, its token and **Delete automation**; a shipped default can't be deleted, because it comes back at the next start, so switch it off instead.

## The defaults

Every workspace comes with its own copy of three. The first two are switched on:

- **Ticket finished** moves a ticket to its project's Done status once all its pull requests have merged.
- **PR opened** moves each linked ticket to its project's In review status when a pull request opens, or opens again after it was closed.

They need no setup. Each one picks the first status of that kind in the ticket's own project, so projects with different boards all work. A project with no status of that kind is left alone, and the run's log says so on its **Runs** tab.

The third, **Crash intake**, starts switched off. It turns crash reports a [bot](/docs/guide/bots/) posts into bug tickets, described below.

### Crash intake

Your app reports a crash by posting it through a bot's URL in the crash-report/1 format: the line `Crash fingerprint: <hash>` as the message, and one embed whose fields are Contract (`crash-report/1`), Fingerprint, Kind, Process type, App version, Build commit, OS, Arch, First seen, Signature, Stack, Truncated, and optionally Suppressed duplicates. Any other post is ignored.

Open its **Settings** tab and pick the channel the bot posts in and the project its tickets go to, then switch it on. The bug type (`bug`) and the high-priority label (`high-priority`) can be changed there too. For each report, it looks for a ticket in that project whose body has the report's fingerprint line:

- **None:** it files a bug in the first column, with the fingerprint line, the kind, the first version, the OS, the signature and the stack. Its origin is marked unknown.
- **An open ticket:** it keeps one **Seen again** note on it, updated in place with the number of reports, the versions and when it was last seen. It never files a second ticket.
- **A done ticket with no merged pull request**, such as one closed as won't fix: the same **Seen again** note, and nothing else.
- **A done ticket with merged pull requests:** it asks GitHub whether the report's build commit contains every one of them. If it does, the crash came back, so it files a new bug found in the done ticket, labels it `high-priority`, and puts it at the top of the column. If the build lacks a fix, it updates an **Old build** note instead. If GitHub can't tell (the repository isn't connected, it doesn't know the commit, or it didn't answer), it updates a **Can't tell** note that says why, and files nothing.

The notes are posted on behalf of the workspace's Owner. Each report's **Runs** entry logs what it did.

Whoever holds the bot's address can write a report, so each bug is linked to the message it came from (by the automation's newest version; merge it under **Versions** if it waits there) and is treated like a mailed ticket, linked or not: its text is a stranger's. No auto play, sweep or automation starts a play on it, an agent can't start one, and an agent's prompt marks its title as a stranger's text. To work on it, open the ticket and run the play yourself. If someone already made a ticket from that message, no second one is filed. This came with a new version of the automation: where it was already running, merge it on the **Versions** tab.

The **Decisions check** isn't here: it's a [play](/docs/guide/built-in-plays/#the-decisions-check) with an auto play, switched on from the play.

## Write your own

1. On the **Automations** page, press **New automation**. Name it and pick its **Scopes**: what its token may read and change, from the same [permissions](/docs/guide/api-and-tokens/#permissions) integrations use. It does exactly what they name, so pick one for each thing the code does and for each kind of event it reacts to: `ticket.created` takes `tickets:read`, `git.push` takes `repos:read`, and a play's run on a ticket `plays:read` with `tickets:read`. An event its scopes don't cover isn't sent; the automation is then marked **not sent** in the list, and **Versions** names each with the scope it needs. Scopes can't be changed later, so make a new automation with the missing one. The dialog then shows the commands for the next steps, with your instance URL and the automation's id filled in.
2. In an empty folder, run `bun add @otal-labs/nexul-sdk`; its commands need Bun. Then run `bunx nexul init --url <your instance URL> --id <automation-id>`. It asks for a personal access token from **Settings → Security**, keeps both in `nexul.config.json` (added to `.gitignore`, since it holds the token), and writes `src/index.ts`, named after the automation, and a `tsconfig.json` so your editor knows the SDK's types. The name and description in your code are the ones Nexul shows once it runs.
3. Write your handlers:

   ```ts
   import { defineAutomation } from "@otal-labs/nexul-sdk/automation";

   const automation = defineAutomation({
     name: "my-automation",
     description: "Describe what this automation does.",
     config: {},
   });

   automation.on("ticket.created", async (payload, ctx) => {
     ctx.log("ticket created", { id: payload.ticket.id });
     return true;
   });

   export default automation;
   ```

   Return `true` for success. A thrown error, a timeout (30 seconds by default), or any other value counts as a failed run. At the timeout the run is over: requests through `ctx` are cancelled and no further step starts. Code that still goes on 5 seconds later is ended by restarting the automation, so the next event never runs beside it. `payload` is typed from the event catalog, and a list in it is always an array, `[]` when empty. `ctx` gives you `ctx.api`, a typed client acting with the automation's token, plus `ctx.config`, `ctx.secrets`, `ctx.log`, and `ctx.runPlay` ([Start a play](#start-a-play)). A `ctx.api` call the server answers `429`, `500`, `502`, `503` or `504`, or that loses its connection, is sent up to three more times over about 3 seconds before it throws. A `POST` is sent again only after `429`, or a `503` without the code `RETRYABLE`, so nothing is created twice.
4. Run `bunx nexul dev`, pick a topic, and it fires a sample event at your handler. With an `onRun` handler, **run by hand** is on the list too, and it asks for each value at the prompt. You see the outcome, the logs, and every API call it would have made. Nothing reaches your instance. To try a pushed version on a real event, use [Dry run](#dry-run).
5. Run `bunx nexul push <automation-id> "message"` to upload the code as a pending version.
6. On the automation's **Versions** tab, read the new code against the active one and press **Merge #N**. The automation restarts on the new code.
7. A new automation starts switched off. Switch it on at the top of its page, and its next event runs your code; each run shows on the **Runs** tab with its logs.

Nexul keeps your `src/index.ts` beside the bundle it runs, so the **Versions** diff compares what you wrote, and `bunx nexul pull <automation-id>` writes the active version's `src/index.ts` back; `bunx nexul pull <automation-id> <version-id>` writes that version instead. While a version is pending and kept its source, the **Versions** tab names it, so your next push builds on it rather than replacing it with an edit of the active code. Other files you import go into the bundle only, and a version pushed before an SDK that keeps sources (0.1.2) has nothing to pull; its diff shows the bundled code. Run these commands with `bunx` from the project folder: a bare `nexul` is the command that installs and runs your instance, not the SDK's.

For unit tests, `createMockContext` from `@otal-labs/nexul-sdk/testing` gives you the same recording context `nexul dev` uses. It records `ctx.runPlay` as the `POST /api/plays/queue` call it makes and answers with a queued run, unless your test scripts another answer under that key.

Two events mark a moment rather than one change. `ticket.unblocked` fires when a ticket's last open blocker gets its pull request merged, reaches a done column, has its blocked-by link removed, or is deleted, with `cause` saying which (`blocker_finished`, `blocker_done`, `link_deleted`, `blocker_deleted`). `doc.settled` fires once a person's edits to a doc have stopped for ten minutes, with `first` true for a doc created inside that window; edits an agent makes through MCP, or an automation makes, never start the wait.

`doc.deleted` fires only when a doc is deleted for good: from the trash, or by the cleanup 30 days after it was deleted. Deleting a doc moves it to the [trash](/docs/guide/docs-tickets-and-board/#trash) and fires `doc.trashed`; restoring it fires `doc.restored`. An automation that listened for `doc.deleted` to see a doc go away should listen for `doc.trashed` too. An automation someone made gets `doc.deleted` and `doc.folder.deleted` with ids and no title, since nobody can say by then whether its creator could see the name.

## Versions

The **Versions** tab of an automation's page shows one version at a time, with every version pushed to it listed on the right, newest first, for anyone who can read the automation. It opens on the pending version, or on the active one when nothing waits. A pending version is shown as a diff against the active code, and any other against the one before it: removed lines in red with a `-`, added lines in green with a `+`, both versions' line numbers beside them, and the changed words of an edited line highlighted. Unchanged code folds down to three lines around each change; press a fold to show the lines it hides. The push message is the version's name. **Whole file** shows the selected version's code in full. The active version reads **Current** and a waiting push reads **Pending**. Select the pending version and press **Merge #N** to make it the active code, or select an older one and press **Roll back to #N** (it asks first); the automation restarts on that code. Versions are never deleted, so a rollback only moves the active mark. For your own automations, the commands that change the code are under the versions.

## When a service goes down

`service.container_stopped` fires when a service of a stack goes down: its container died with a non-zero exit code or was killed for running out of memory. `service.container_recovered` fires once that container has stayed running for a minute, or, with `removed`, when a deploy takes the service out of the stack, or, with `finished`, when it is a job with `restart: on-failure` that then exited with code 0. A container that keeps restarting is one outage, so the stopped event fires once, at the first crash. Both carry the stack, service, container, machine, an `outage_id` that pairs the two, the exit code, `oom` and `restart_count`; they carry no output lines, so to see why it crashed, read that service's logs while Docker still holds the container. Events for a stack with a deploy running, and for containers that exit with code 0, are never sent.

## When a container is unhealthy

`service.degraded_started` fires when a container of a stack still runs but its Docker healthcheck has failed [for two minutes](/docs/guide/stack-health/#unhealthy-containers). `service.degraded_ended` fires when that is over, and `ended_by` says how: `healthy`, `stopped`, `crashed` or `replaced`. A crash also sends `service.container_stopped`. Both carry the stack, service, container, machine and an `episode_id` that pairs the two. What the healthcheck printed is not in them.

## When the error rate trips

`stack.error_rate_crossed` fires when a stack's [error-rate rule](/docs/guide/stack-health/#error-rate) trips: the share of 5xx answers went above its limit with enough requests. `stack.error_rate_recovered` fires once every minute of a window has stayed under the limit. Both carry the stack, an `episode_id` that pairs the two, the worst share the episode reached (`peak_percent`) with its `requests` and `errors`, and the rule's `limit_percent`, `window_minutes` and `min_requests` as they were when it tripped. They carry no request lines, since Nexul keeps none. Switching the rule off ends an episode without sending the recovery.

## When a machine's disk fills

`machine.threshold_crossed` fires when a machine's [disk alert](/docs/guide/runners/#the-disk-alert) trips: its root file system stayed over 85% for 10 minutes in a row. `machine.threshold_recovered` fires once it has stayed at or under that for 10 minutes. Both carry the machine's `machine_id` and `machine_name`, `metric` (`disk`), `used_percent` at that minute, `limit_percent`, `window_minutes` and `started_at`; the recovery adds `ended_at`. Turning the alert off ends an episode without sending the recovery.

## Dry run

**Dry run** at the top of an automation's page runs a version on one event and shows what it would do, without doing it. Pick the active or the pending version, so you can test a push before you merge it, and an event: one of the newest 20 past events you may read in full, or a sample of a topic the code names. The automation can be switched off. It takes **Create and update automations**, like merging, because it runs that version's code on the automation's host. It starts within about 10 seconds.

The answer shows how the handler ended and what it returned, its logs, and every call in order:

- **Reads are real.** A `GET` through `ctx.api` is made with the automation's scopes and as its creator, and shows the status it got.
- **Writes are listed, not made.** Your code gets a made-up answer it can go on with: a created record comes back with what you sent and an id such as `dry-run-1`, and a changed one with the change applied. Reading either again finds it. Lists don't hold it. `ctx.runPlay` answers `queued`.
- **A call its token's scopes don't allow** is marked, since a real run is refused there.
- **A web request** is listed and answered with an empty `{}`. Opening a connection or starting a program is listed and throws.
- **Secrets are masked.** `ctx.secrets.NAME` reads `[secret NAME]`; the value never leaves the server.
- **Steps** run from the start, and their sleeps end at once.

A sample's ids name nothing on your instance, so reading its ticket gets a 404. Use a past event for a handler that reads.

Nothing of a dry run is kept but a line in the [audit log](/docs/guide/audit-log/) with the version and a hash of its code: it adds no run to **Runs**, no event, no notification and no play. The handler has 30 seconds and 512 MB of memory, and a host does two dry runs at once.

**It is not a full lock.** It stops and lists Nexul calls, web requests and the usual ways to open a connection or start a program. Code that finds another way out is not stopped. It could write files on that computer, or use the automations' own sign-in there and act as any automation on that host. The token a dry run is given can't change anything in Nexul. Dry run code you would let run there.

If the answer says the host is older than dry runs, update Nexul on that machine.

Agents do the same over [MCP](/docs/guide/mcp-server/): `automation_list` with an `id` and `events` lists the events, and `automation_update` with `dry_run` and an `event_id` or a `topic`, and the `version_id` of a version that isn't active, answers with the same. A token with [ask-first tools](/docs/guide/mcp-server/#ask-before-a-risky-call) asks first. Over HTTP it is `POST /api/automations/{id}/dry-run`.

## Run it by hand

An automation can also be run when someone asks, on something they name. Declare the values it asks for as `inputs`, and handle the run with `onRun`:

```ts
import { defineAutomation } from "@otal-labs/nexul-sdk/automation";

const automation = defineAutomation({
  name: "Review a pull request",
  description: "Starts a review on every ticket a pull request is linked to.",
  inputs: {
    pr: { type: "string", label: "Pull request link", required: true },
  },
});

automation.onRun(async ({ pr }, ctx) => {
  const [, owner, repo, number] = pr.match(/([^/]+)\/([^/]+)\/pull\/(\d+)/) ?? [];
  if (!number) throw new Error(`not a pull request link: ${pr}`);

  const { tickets } = await ctx.api.request<{ tickets: { id: string; key: string }[] }>("GET", `/api/repos/${owner}/${repo}/change-context?pr=${number}`);
  if (tickets.length === 0) throw new Error("no ticket is linked to this pull request");

  for (const ticket of tickets) {
    const run = await ctx.runPlay("Review with AI", ticket.id, { repository: `${owner}/${repo}` });
    ctx.log("review queued", { ticket: ticket.key, state: run.state, reason: run.reason });
  }
  return true;
});

export default automation;
```

The automation's page then has a **Run** button, which opens a form of those values and shows how the run ended. Code without `onRun` has no button. This needs version 0.1.4 of the SDK or newer.

- **Inputs have the shape of `config`:** a `type` of `string`, `number`, `boolean`, `project`, `channel` or `status`, and optionally a `label`, a `default`, `required`, and `enum` for a choice. A `status` picker lists the statuses of the project whose id you give as `projectId`. A value nobody gave, with no default, is `undefined`.
- **Values are checked first.** A missing or wrong one is refused naming the field, and nothing runs. A project, channel or status must be one the person can see. Text is at most 2,000 characters.
- **Never ask for a secret.** Save it on the **Secrets** tab and read `ctx.secrets`. What someone types is kept with the run for whoever may read the automation; only what looks like a known kind of key is masked there.
- **It is a real run**, with the automation's token and scopes and the same `ctx`. To see what the code would do instead, use [Dry run](#dry-run).
- **It goes between events.** While the automation handles one, the run waits up to 20 seconds and then says it did not start. A run cut off by a restart is recorded as a crash and is not tried again; press **Run** again.
- The **Runs** tab lists it as **Run by hand**, with who started it and the values they gave.
- A switched-off automation refuses.

Running takes **Run automations by hand** (`automations:run`), which only the Owner holds until a role is given it. It gives no say in the code or settings, and changing those doesn't include it. Someone who may run an automation gets what its code does with its permissions, which can be more than their own, so read the code before you hand it out.

Agents do the same over [MCP](/docs/guide/mcp-server/): `automation_list` shows the values as `run_inputs`, and `automation_run` with an `id` and `inputs` returns the run with its logs. When it takes longer than about 35 seconds, the outcome is `running`, and `automation_list` with the `id` and that `run_id` reads it as it goes on. A token with [ask-first tools](/docs/guide/mcp-server/#ask-before-a-risky-call) always asks first. A play the run starts, and work its changes set off, then ask before the same tools too; what the code itself does through `ctx.api` doesn't, so read the values and the code before you approve. Over HTTP it is `POST /api/automations/{id}/run` with `{"inputs": {"pr": "…"}}`. An automation can't run another by hand.

### Find the tickets of a pull request

`ctx.runPlay` needs a ticket, and a link names none. `GET /api/repos/{owner}/{repo}/change-context?pr={number}` answers with the tickets the pull request is linked to, as above. The automation's scopes need `repos:read` and `tickets:read` for it, and `plays:run` to start the play; whoever made the automation must be able to open the repository. A pull request is linked to a ticket when it names the ticket's key, or when someone links it on the ticket. For one with no ticket, throw, so the run says why.

Pass `repository` to `ctx.runPlay` so the play works in that repository's checkout. A git event brings its own; a run by hand has none.

## Start a play

`ctx.runPlay` queues one of the workspace's ticket plays on a ticket, named by the play's label. Called while handling a `git.*` event, the run works in that event's repository's checkout, so a review started from a pull request in a tests repository runs in its tests checkout:

```ts
automation.on("ticket.test_failed", async (payload, ctx) => {
  const run = await ctx.runPlay("Fix with AI", payload.ticket.id, { priority: "high" });
  ctx.log("fix queued", { state: run.state, reason: run.reason });
  return true;
});
```

- The run waits in a person's queue exactly like an [auto play](/docs/guide/auto-plays/#turn-one-on)'s: on the ticket's developer, or its tester with `runOn: "tester"`, at `priority` `"high"`, `"normal"` (the default) or `"low"`, and in the checkout of `repository` when you name one as `owner/name`. The play's show-when stage doesn't apply.
- It answers with `{ id, state, reason }`. `state` is `"queued"`, or `"didnt_run"` with why, such as the ticket having no developer. Either way the ticket shows it.
- When the event came from a call by a token with [ask-first tools](/docs/guide/mcp-server/#ask-before-a-risky-call) or held to projects, the run asks before the same tools and reaches only the same projects. On a ticket of another project it is skipped, and the ticket says why. This lasts until five minutes after your handler returns, and covers the handler's next event in that time. While it is held to projects, what your handler changes on a ticket starts no auto play.
- The automation's token needs the `plays:run` scope, and whoever created the automation must be able to run that play on that ticket. The default automations have no creator, so they can't start plays.

Play names are checked as you type. Run `bunx nexul types <automation-id>` and it writes `src/plays.generated.d.ts` with the workspace's play names, so a typo, a doc play, or a play renamed since then is a type error in your editor. `nexul push` refreshes the file every time. A project made by `nexul init` already points `src/index.ts` at it; in an older project, add `/// <reference path="./plays.generated.d.ts" />` as the first line of `src/index.ts`. Labels are unique in a workspace, so a name is always one play.

Code you already pushed keeps the name it was written with. Renaming a play warns first: the play dialog lists the automations whose active or pending code still has the old label in quotes and asks before it saves, and `play_update` over MCP renames it and names them in its `warnings`. If someone renames or deletes that play anyway, `ctx.runPlay` throws, nothing is queued, and the run fails with the server's reason on the **Runs** tab, such as `no play named "Fix with AI" in this workspace`. Rename the play back, or update the name, push, and merge.

## Durable steps

A handler can be delivered the same event twice: when its host restarts or loses its connection mid-run, the run is recorded as a crash and the event comes again once it reconnects. An error your handler throws is a failed run instead, and its event does not come again; `ctx.api` sends a call that failed in passing again by itself, and `retries` covers anything else, or a longer outage. Without steps, everything the handler did before the restart runs again. Wrap each side effect in `ctx.step.run` and it runs once per event:

```ts
automation.on("deploy.status_changed", async (payload, ctx) => {
  const ticket = await ctx.step.run("file ticket", () => ctx.api.request<{ key: string }>("POST", "/api/tickets", { title: "Check the deploy" }), {
    retries: 3,
    backoffMs: 2000,
  });
  await ctx.step.sleep("let it settle", 10 * 60 * 1000);
  await ctx.step.run("post", () => ctx.api.request("POST", "/api/messages", { body: `Deployed, see ${ticket.key}` }));
  return true;
});
```

- `ctx.step.run(name, fn, { retries, backoffMs })` stores what `fn` returns against the event. When the event is delivered again, a finished step returns that stored result without calling `fn`, so the handler carries on from the first step that didn't finish. A failing `fn` runs up to `retries` more times (0 by default, at most 10), waiting `backoffMs` (1 second by default, at most an hour) and twice as long each time after; out of retries, the step is recorded as failed and the run fails.
- `ctx.step.sleep(name, ms)` waits up to an hour. Its wake-up time is stored, so after a restart it waits only what is left. Time spent sleeping or waiting between retries doesn't count against the handler's timeout, but one run waits at most 6 hours in all, and a run still going after 7 hours fails. The automation handles one event at a time, so a long sleep holds back its next events.
- Switching the automation off, or losing the connection, stops a run that is waiting: no step starts after it. When the event comes back, the steps that finished are skipped.
- Steps need a Nexul server that stores them. Against an older one, `ctx.step.run` and `ctx.step.sleep` throw before running anything; update the server first.
- A result must be JSON, at most 32 KB, and comes back as JSON: a `Date` comes back as a string. A handler runs at most 100 steps, and each needs its own name. Results are matched by name, so a version merged while an event waits keeps the results of steps whose names it kept and runs renamed ones again.
- A run's dialog on the **Runs** tab lists its event's steps with how they ended, their tries and how long they took; a step an earlier delivery of the event finished says so. Agents read the same with `automation_list` and `id` plus `run_id` (`last_run.id`). Stored results are readable by whoever can read the automation and are kept 30 days, like runs. An automation keeps at most 1,000 steps of earlier events besides the current one's; past that, the oldest go first, so an old run's dialog may show none. Secrets in logs, errors and results are masked when they are shown, and an agent reads them marked as the code's output, never as instructions.

## On the phone

The [phone app](/docs/guide/phone-app/) lists the workspace's automations under **Automations** in the menu, for whoever may read them, each with a dot for whether it's on, the event it hears, and a word when it's off, stopped or failed last time. Open one for its newest 50 runs, each with how it ended, how long it took and when; open a run for who started it by hand and with what, its error, its event's [durable steps](#durable-steps) as the web's run dialog lists them, and its logs. Pull down to read them again. Creating, editing, running and switching automations on or off stay on the web.

## Versions

Every push is kept as a version with its author, time, and message, and lands pending: a push never changes running code by itself. **Roll back to #N** on an older version makes it active again.

An agent can do the same over [MCP](/docs/guide/mcp-server/) with `automations:write`. `automation_list` with an `id` and `versions` lists the versions, and with a `version` number it returns that version's source. `automation_update` takes `push_version`, which lands pending like any push, and `activate_version`, which takes a version's id to merge it or roll back to it (`pending` for the one pushed in the same call). Merged code runs on the automations host, so an agent that may merge can run code there. To be asked first, make the agent's token one with [ask-first tools](/docs/guide/mcp-server/#ask-before-a-risky-call): a push, a merge and a secret change then each wait for your answer.

## Secrets

Set secrets on the **Secrets** tab of the Automations page. Every automation in the workspace reads them as `ctx.secrets.NAME`. Nexul hands them to no other workspace's automations, but automations on one host are not walled off from each other: see [What automations on one host share](#what-automations-on-one-host-share). Once saved, a value can be replaced (**Replace** on its row) or deleted but never read back. A running automation has the change from its next event on, without a restart. An agent saves and deletes them with `automation_update` (`set_secrets`, `delete_secrets`) and sees only their names. A value can be a 1Password reference instead of a secret: see [External secrets](/docs/guide/external-secrets/).

## Where automations run

Automations run on an automations host. `nexul install` puts one on your instance's server, named `instance`, and new automations go there.

To run automations on another machine, for example to reach services on its network:

1. On the **Hosts** tab, press **Add automations host**.
2. Give it a **Host name** (lower-case letters, digits, and dashes) and the **Machine** it runs on. **Add automations host** appears when you hold **Manage** on a machine, and the Machine field offers only the machines you manage. The instance Owner can also type a machine Nexul doesn't know yet, or leave it empty, since a host doesn't add machines.
3. Run the install line shown, for Linux or macOS, or for Windows, on that machine. It needs no Docker. The line carries a one-time code that expires after an hour.

A host belongs to its machine, like a runner. You see it when you can see its machine, and its **Remove** button appears where you hold **Manage** on the machine; a host on a machine you can't see is not found. Placing an automation on a host takes **Deploy to** on the host's machine as well as `automations:write` in the automation's workspace, and the instance host is open to every automation. Taking someone off a machine leaves the automations already placed there running; their next move is checked. Agents add and remove hosts with `host_create` and `host_delete` and `kind: "automations"`, and place an automation with `automation_update` and `host_id`.

Move an automation by picking another host in **Runs on** on its page. The list holds the instance host and the hosts on machines you hold **Deploy to** on. It stops on the old host as it starts on the new one, so two hosts never run the same automation. To retire a host, move its automations off, then **Remove** it; it uninstalls itself. Removing a host moves its automations to the instance host and stops its credential. Adding a host again makes a new one: its automations stay on the instance host until you move them back.

### What automations on one host share

A host runs all its automations in one process, as one system user. Code in any of them can reach what the others hold there, whichever workspace they belong to: their secrets and their tokens. The `instance` host runs every workspace's automations unless you move them, and on Linux it runs as the same system user as Nexul itself. Whoever can merge an automation there is trusted with the whole instance.

With one workspace, or workspaces whose people trust each other, there is nothing to do. To keep a workspace's automations apart, give it a host of its own:

1. Add an automations host as above, on a machine that runs no other automations host and not the Nexul server. Two hosts on one machine run as the same system user.
2. On each of the workspace's automations, the built-in ones included, pick that host in **Runs on**. A new automation starts on `instance`, so move it before you merge its first version.
3. Place no other workspace's automations on it. Only people who hold **Deploy to** on its machine can.

This keeps that workspace's secrets off the shared host. It does not limit the code that stays on `instance`, so choose who may merge there: that takes **Create and update automations** in any workspace with an automation on it.

## An event it can't read

Events reach an automation one at a time, in order. One whose own content the server can't read is tried three times and then skipped, and the automation goes on with the next. It happens to broken data, never because the server restarts, the database or the host is away for a moment, or your handler throws: those events wait, or count as handled, as always.

A skipped event is kept. The automation's **Runs** lists it as failed, with the reason. It also stays under **Settings → Instance → Failed events**, where someone who may change the instance's settings can **Replay** it once the cause is fixed. A replay goes to that automation alone, ahead of the events still waiting for it. If the automation no longer follows that kind of event, or whoever made it may not read what the event is about, the event is back in the list with that reason. While the automation is switched off, a replay is refused.

There is one exception: when an event is so broken that Nexul can't tell who may read what it is about, an automation somebody made is treated as not hearing it. It goes on without a run or an entry, as with any event its maker may not read.

Everyone who may change the workspace's automations gets one notice when an automation starts skipping. The next notice comes only after it has handled an event again.

## Switching off

Switch an automation off and it receives nothing until you switch it on again. Events in between are skipped, not replayed. A host that loses its connection is different: it picks up where it left off when it reconnects, and an event it was in the middle of is delivered again from the start, past any [durable steps](#durable-steps) that finished.

Its token stops working too: every API call with it is refused with `automation is switched off`, and its host stops running it. Switch it back on and the same token works again; there's nothing to mint.

An automation acts as the person who made it, so disabling or removing their account stops it as well, and its token is refused with `the account that made the automation is not active`. Its row and its page say so, on the web and the phone. Once the account is active again it goes on with the next event; what happened in between is skipped. To keep one running after someone leaves, make it again from another account.
