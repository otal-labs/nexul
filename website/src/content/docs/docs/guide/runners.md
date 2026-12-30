---
title: Runners
description: Add the services that build and deploy on your machines, scale them, and remove them.
sidebar:
  order: 5
---

A runner is a service on one of your machines. It connects out to the instance over a WebSocket and runs `docker` and `docker compose` against that machine's own Docker. The instance never connects in and holds no SSH keys.

`nexul install` already put one on your server, named `instance`. You can deploy with it straight away.

A computer someone adds for their own agent work runs a runner of its own too. It never builds or deploys, and it never shows on the **Runners** page or as a machine, for anyone: only the person who added it sees it, with their computers.

## Reading the page

The line under the title counts the fleet: runners online out of all of them, how many are busy, how many are offline, how many runner codes are still unused, and how many jobs wait. While a job waits, **Waiting for a runner** lists the queue in order, each job with its kind, why it waits on the machine it needs (**no runner online**, **all runners busy**, or **next in line**), how long it has waited and who started it. A job of a stack whose deploys you may not see, waiting or running, shows only as **another stack** with its kind. A narrow window shows the first three, a wide one the first five; **Show more** lists the rest.

Below it, every machine you are on is one band in a single list, with its runners under it, one line each, stepped in under the machine's name: the name, what the runner is doing (the job it runs, with how long it has run and who started it, **idle**, or **offline** with when it was last seen), and its version at the end of the line. In a narrow window the page leaves out who started a job. A name too long for its column keeps its end, and hovering it shows the whole name. A runner on an older release than the instance shows **↑** after its version. A code made for a machine and not used yet sits under that machine, and runners and codes that belong to no machine are listed last, under **No machine**.

A machine's band stays at the top of the page while you scroll through its runners. Its arrow folds the machine to its band and shows how many rows it hides; a machine whose runners are all offline starts folded.

## Who sees a machine

The **Runners** link shows in the sidebar, the command palette and the phone's menu only for someone who sees a machine or can add one; the page itself opens for every member by its address and shows the machines you are on, with their runners and the jobs queued for them. A machine you aren't on isn't there at all: not in the list, not in a picker, not over the API or MCP, and its runners' live updates never reach you. The instance Owner (the Owner of the default workspace) sees every machine. Everyone else is put on a machine by a rule on it, for a role or for a person, and an Owner of another workspace is no exception.

What you can do on a machine you are on comes from four permissions: **Deploy to**, **Manage**, **Delete** and **Run commands**. Your roles' `machines:deploy`, `machines:write`, `machines:delete` and `machines:shell` set them, and the machine's rules can allow or deny each on top. Adding a runner to a machine that exists, changing its stack root, discovering what runs on it and removing one of its runners all take **Manage**.

After an upgrade from a release that listed every machine to everyone who could read machines, only the instance Owner is on each machine, and the old `runners` and `machines:read` permissions are gone. Add people back with a rule on each machine.

## People on this machine

Each machine's band on the **Runners** page shows who its rules reach, for the instance Owner and anyone holding **Manage** on it: **Only you** on a machine nobody has a rule on, otherwise the roles and people they name. Click it, or open the band's **⋯** or right-click the band and pick **Permissions…**, to open the permissions panel.

The panel sets five permissions: **See**, **Deploy to**, **Manage**, **Delete** and **Run commands**, each Allow, Fallback or Deny, for a role of any workspace (named with its workspace, such as "Member in Northwind") or for a person. Allowing See is what puts someone on the machine: the list, the pickers and the live updates start showing it to them. **Check access** shows a person's answer for each permission and the rule or role it came from. You can't allow what you don't hold on the machine, nor lift a Deny on it, but you can always add a Deny. A change shows at once to the person it names and to everyone who manages the machine. Someone denied a permission on a machine, or **See** there, can't give a role that carries it to anyone, or add it to a role.

With the API or MCP, a machine's rules are `resource_type: "machine"` on `PUT /api/permissions` and `permission_overwrite_update`, with the actions `machines:see`, `machines:deploy`, `machines:write`, `machines:delete` and `machines:shell`. `GET /api/machines` and `machine_list` list the actions you hold on each machine.

## Machines

Every runner belongs to a machine, and a stack deploys to a machine rather than to a runner. Any connected, idle runner on that machine picks up the job, so you scale a machine by adding runners to it. Jobs wait in the queue while no runner on the machine is connected. A job Nexul can't prepare, because GitHub gives no clone token for example, holds up no other: its log says what it waits for, it is tried again for 15 minutes, then fails with the reason. When GitHub names a time to come back, as for a rate limit, it waits for that time instead, for up to six hours in all. The log names only the kind of failure; the server's own log has its full text.

Each machine has a stack root, the directory its stack checkouts live under (`stacks/<slug>/repo`). Click it on the machine's band on the **Runners** page to change it. A stack keeps its location once it has deployed.

## Disk and memory

Each machine's runner reads the machine's disk and memory once a minute and sends them to the instance. Disk is the root file system, used of what is there to use, as `df /` reports it; memory is what is in use out of the total, as `free` reports it (a machine that is not Linux reports disk alone). Nexul keeps one reading per machine per minute, however many runners the machine has, for 7 days, and drops older readings as new ones arrive. A computer someone adds for agent work sends none.

An unfolded machine on the **Runners** page shows its last 24 hours under its band, on the web and, from a disk notice, on the phone: **Disk** and **Memory**, each with its latest percent and amount, as a line that is the worst minute of each point and breaks where no reading arrived, so a runner that was offline reads as a gap and never as a level. The lines move as readings arrive. A machine with no reading in the last day says so.

### The disk alert

Under the charts, **Alert when disk stays over 85% for 10 minutes** is the machine's disk rule. It is off on every machine until someone turns it on, and the switch takes **Manage** on the machine. With it on, ten minutes in a row over 85% open an **episode**: the line reads **Over 85% since 10:42** beside a dot, [Topology](/docs/guide/topology-and-dns/) shows **disk alert** beside the machine's name, and everyone who holds **Manage** on the machine gets one [notification](/docs/guide/docs-tickets-and-board/#inbox), such as `Disk on build-box at 91%, over 85% for 10 minutes`. Ten minutes in a row at or under 85% end it, with one more notification, `Disk on build-box is back under 85%`. A stretch with a missing minute neither opens nor ends one. Turning the rule off ends an open episode without the second notice. The limit and the window are the same on every machine.

Opening and ending an episode publish `machine.threshold_crossed` and `machine.threshold_recovered`, which [automations](/docs/guide/automations/#when-a-machines-disk-fills) can act on.

`GET /api/machines/{id}/metrics?hours=24` serves the chart, from 1 to 168 hours, each point the worst minute it covers (one point a minute up to a day, wider past it) and `null` where no reading arrived; it needs **See** on the machine. Agents read it with `machine_list`, the machine's `id` and `metrics: {}` (or `metrics: {"hours": 168}`), see the rule as `disk_alert` and `disk_alert_since` on every machine, and switch it with `machine_update` and `disk_alert`. `PATCH /api/machines/{id}` takes `disk_alert` too.

## Commands on a machine

Nexul can run a command on one of a machine's runners and keep the record of it, for checking a server from the browser or for an agent. **A command runs as the user the runner runs as, and on Linux that is root**: whoever runs a command there can do anything on that server.

So it takes three things, and all three start off:

- **The runner's own opt-in, at the machine.** A runner installed with `--allow-shell` takes commands; without it the runner refuses every one, whatever Nexul's switch says, and Nexul can never turn this on. On the machine, `sudo nexul shell on build-box-1` turns it on for an installed runner (the instance's own is called `instance`) and `sudo nexul shell off build-box-1` turns it off again; each restarts the runner. A runner reports this switch when it connects, so the **Commands…** dialog says when it is off and shows the command to run there, with a copy button, instead of **Open terminal**.

  ```sh
  sudo nexul install runner --server https://nexul.example.com --name build-box-1 --code nxe_… --allow-shell
  ```

- **The machine's switch in Nexul.** Open the machine band's **⋯**, pick **Commands…**, and turn on **Run commands from Nexul**. Turning it off stops every command and closes every terminal on the machine.
- **Run commands** (`machines:shell`) on the machine, for whoever runs one. No role holds it after an upgrade; the instance Owner holds it on every machine, and a role gets it like the other machine permissions, with a role bit or a rule on the machine. A scoped API token needs `machines:shell` among its own scopes. Taking it away stops the commands that person has running there and closes their terminal.

The same three things open [a terminal inside a stack's container](/docs/guide/creating-stacks/#a-terminal-inside-a-container).

The same **Commands…** dialog opens a terminal: pick the runner when the machine has several and click **Open terminal**. The dialog is a live shell on the runner, `bash` as a login shell (else `sh`), or PowerShell on Windows, as the runner's user in its home folder: `cd` sticks, history, Tab, Ctrl+C and full-screen programs such as `top` work, and it follows the dialog's size. Escape goes to the shell; the close button closes the dialog and ends the shell and everything it started, and typing `exit` closes it too, while a shell that ends with a failure keeps it open with its exit code. Four terminals stay open at a time per runner. An agent's `command_run` runs one command line instead, with no input, for 60 seconds unless told otherwise and at most 5 minutes; four run at a time per runner and the rest wait. The list under it shows the newest terminals and commands with how each ended, which runner ran it and who ran it; a row opens what it printed in a dialog, a command's output live while it runs and a closed terminal's screen replayed, and **Stop** ends a running one and everything it started. A runner that is offline, or that disconnects, fails the command or closes the terminal.

Every command and terminal is recorded: the command line, who ran it, from where, when and how it ended are kept for good, and the output (its last MiB) for 30 days; a terminal keeps what it printed, never what was typed. Everyone with **Run commands** on the machine sees the record, and nobody else does. One that ran [inside a stack's container](/docs/guide/creating-stacks/#a-terminal-inside-a-container) is on the same list and names the container. Agents run one with `command_run` and `runner_id` (a runner's `id` from `machine_list`), and read the record back with `machine_list`, the machine's `id` and `commands: {}`.

## Deleting a machine

A machine you hold **Delete** on has **Delete** in the **⋯** menu on its band on the **Runners** page, and in its right-click menu. The confirm names what goes: the machine, the rules for who sees, deploys to, manages and deletes it, and any runner that is offline. Those runners lose their credential, so one that comes back online uninstalls itself. An offline machine is deleted the same way as any other.

A machine can't be deleted while anything uses it. The delete is refused and the message names what is in the way: each stack deployed to the machine (a branch deployment too), each gateway on it, and each runner on it that is connected. For example `machine "edge-box" is still used by stack api, stack web, connected runner build-box-1; move or remove them first`. Move a stack to another machine or delete it from its own page, delete the gateway, and remove a connected runner (see below), then delete the machine. Nothing is removed for you.

Containers of stacks you deleted while the machine was offline stay on it: with the machine gone, no runner is told to remove them any more, also not one you add later under the same name. Remove them there with `docker rm -f` or `docker compose -p <name> down`.

Deleting a machine takes **Delete** on it, not **Manage**, and a machine you can't see is not found. Everyone who saw the machine sees its band leave the page at once. To bring one back, add a runner on a machine of that name: you get every action on the new machine, and the old rules don't return. Agents delete a machine with `host_delete` and `kind: "machine"`, the machine's `id` from `machine_list`, and get the same refusal.

## Automations hosts

An [automations host](/docs/guide/automations/#where-automations-run) follows its machine, as a runner does. The Automations page lists the hosts on the machines you can see, and none on a machine you can't; `machine_list` files each under its machine. Adding a host on a machine that exists and removing one take **Manage** on it, placing an automation on one takes **Deploy to**, and a host on a machine Nexul doesn't know yet is the instance Owner's, since a host doesn't add a machine. A host code is checked again when it is used: if the person who made it no longer manages the machine, the code is refused and a new one is needed.

## Adding a runner

1. Open **Runners** and click **Add runner**. To add one to an existing machine, open the **⋯** on that machine's band and pick **Add runner…** instead (or click **Add runner** under a machine with no runners yet). A runner on a machine that exists takes **Manage** on it; one that makes a new machine takes the **Add machines** permission (`machines:create`), which stays with the instance Owner until they hand it out from **Settings → Instance → Access**.
2. Type a **Runner name**: lower case letters, digits and dashes, up to 32 characters. The runner joins a machine named after the computer's hostname, so runners on one computer share a machine.
3. Click **Create install command** and copy the command for the machine's system:

   ```sh
   curl -fsSL https://nexul.io/runner.sh | NEXUL_VERSION=vX.Y.Z sh -s -- --server https://nexul.example.com --name build-box-1 --code nxe_…
   ```

   ```powershell
   $env:NEXUL_VERSION='vX.Y.Z'; & ([scriptblock]::Create((irm https://nexul.io/runner.ps1))) --server https://nexul.example.com --name build-box-1 --code nxe_…
   ```

   `vX.Y.Z` in those commands is a placeholder for the release the instance is running. The current version is on the [releases page](https://github.com/otal-labs/nexul/releases).

4. Run it on the machine: on Linux as root or with `sudo`, on a Mac as yourself, on Windows in PowerShell (it asks for administrator rights). The dialog shows **Server connected** under the command once a runner with that name connects, with its name and machine.

The install sets up Docker the same way the [server install](/docs/guide/install/) does, enrolls the runner and starts it as the `nexul-runner-<name>` service. The runner then shows as connected on the **Runners** page.

The code in the command works once, for an hour. If the install fails, create a new command. Agents can do the same with the `host_create` MCP tool and `kind: "runner"`.

### Revoking an unused code

A code nobody has used yet is listed on the **Runners** page under the machine it was made for, or under **No machine**, with the time it works until. Open its **⋯** and pick **Revoke code**, and it enrolls nothing; the command that carried it fails with an unknown code, so make a new command. You see the codes you made, the codes for a machine you have **Manage** on, and, as the instance Owner, every runner code. The code itself is never shown again, only its name and machine. Agents list them in `machine_list` (`open_enrollments`) and revoke one with `host_delete` and `code_id`; `host_create`'s result carries that id.

The code that adds a computer is the same kind of code. It is listed under **Unused computer codes** on the Agent page, to you alone, even if you are the instance Owner. See [Paired computers](/docs/guide/paired-computers/).

A runner that makes a new machine puts you on it with **See**, **Deploy to**, **Manage** and **Delete**, in the same step; you hold no more than that, and the instance Owner or anyone with Manage on the machine can take you off. The code checks you again when the runner uses it: if someone else's machine bears that name by then, or you can no longer add machines, the install is refused and you create a new command.

For more runners on one machine, run a new command per runner, each with its own name. Each one is a separate service, and the machine runs one job per runner at a time.

## A 1Password token

A runner can hold a 1Password service account token on its own machine; Nexul never sees it. Set it when you add the runner, with the token in a file (a token is never accepted as a command-line value):

```sh
sudo nexul install runner --server https://nexul.example.com --name build-box-1 --code nxe_… --1password-token-file ./token
```

or later, from standard input, which also rotates it:

```sh
printf '%s' "$OP_TOKEN" | sudo nexul runner 1password build-box-1
sudo nexul runner 1password build-box-1 --remove
```

The command writes the token into the runner's service settings (readable by root only) and restarts the runner. `nexul upgrade` keeps it, and `nexul status` says whether a runner has one, never what it is.

When 1Password refuses the token, the runner's row shows **token rejected** and everyone who can **Manage** the runner's machine gets one inbox notice naming the command above. Reconnecting with the same token sends no second notice; setting a good token and then having it refused again sends a new one. The same notice reaches the people who manage an automations host's machine, and the instance Owner for the server's own token.

When a secret a stack references changes in 1Password after its last deploy, the stack's page, on the web and on the phone, shows **DB_PASSWORD changed since the last deploy** (with every changed variable named, never its value). Anyone who can see the stack sees it; **Redeploy**, beside it on the web and at the foot of the screen on the phone, needs **Deploy** on the stack. Nothing redeploys by itself, and the next deploy clears the notice.

The whole picture, including the other tokens and the limits, is in [External secrets](/docs/guide/external-secrets/).

## Removing a runner

Open the **⋯** on the runner's row, pick **Remove runner** and confirm. It takes **Manage** on the runner's machine. Agents use `host_delete` with `kind: "runner"`. A machine with a connected runner can't be deleted until that runner is removed.

A connected runner uninstalls itself right away, and a job it was running fails. An offline runner uninstalls itself the next time it comes online, so a removed runner never comes back.

You can also remove it on the machine:

```sh
sudo nexul uninstall runner build-box-1
```

This removes the service and tells the instance. If the instance can't be reached, the runner still comes off the machine; remove it from the **Runners** page afterwards. `nexul status` lists the runners installed on a machine.

## Updates

Runners update themselves. When a runner connects to an instance on a different release, the instance tells it which release to run. The runner downloads it from the instance, checks its checksum and the [release's signature](/docs/guide/upgrade/#signed-releases), swaps the binary and restarts. If the signature is missing or wrong, it keeps the version it runs and writes the reason to its log. A runner in the middle of a job finishes the job first. While a runner is behind, the **Runners** page shows **↑** after its version; hover it for the release it moves to.

### A runner that stays behind

If **↑** is still there an hour after the upgrade and the runner isn't busy, read its log on that machine. `refusing the release` means that it couldn't check the new version. The rest of the line says why:

- **The instance did not give its `checksums.txt.sig`.** The instance runs a release from before signing. The runner follows again once the instance is on a signed one.
- **`checksums.txt.sig` does not match.** If you trust the release, the runner was probably off while Nexul changed its signing key, so it knows only the old one. On that machine, run `sudo nexul upgrade --version vX.Y.Z` with a release that was signed with both keys; the release notes name it. The runner then updates itself to your instance's version. For a [paired computer](/docs/guide/paired-computers/), remove it and add it again instead.

## Importing what's already running

A machine may already run containers Nexul didn't deploy, such as a manual `docker run` or a Compose project. Open the **⋯** on the machine's band on the **Runners** page and pick **Import from this machine**. Choose the machine and the project the stacks will join, press **Discover**, and Nexul lists the containers, compose groups and gateways it finds, all ticked; untick what to leave alone and press **Import**. They are adopted as unmanaged stacks. An import never joins a stack of another project: a compose group or container whose name one already has on that machine is refused, and nothing is imported until you untick it.

An unmanaged stack shows on the [topology canvas](/docs/guide/topology-and-dns/) and can be exposed, but cannot be deployed until you attach a repository to it. Deleting an unmanaged stack leaves its containers running, because Nexul didn't start them; attaching a repository makes it managed, and deleting it then removes its containers.
