---
title: Upgrade
description: Move the instance to a new release from the web app or the server, roll back, and restore a database snapshot.
sidebar:
  order: 2
---

An upgrade swaps the binary of every Nexul service on the machine and restarts each one. Expect under a minute of downtime.

## Before you upgrade

- **Free disk.** An upgrade copies the database twice and compacts it once (see [below](#what-happens-to-the-database)), so it refuses to start unless three times the database's size plus 64 MB is free beside it, and says how much is missing. A `data/backups/` folder on another disk needs the same there. The five snapshots kept can take up to five times the database. `du -h /data/nexul/data/nexul.db` shows the size with the default install directory.
- **Time.** The rehearsal, the snapshot, the migrations and the compaction each take seconds per gigabyte. On a 1.7 GB database the rehearsal took 9 seconds while the old release kept serving, and the new server served 14 seconds after the restart, 71 migrations and the compaction included; the file shrank to 956 MB.
- **Deploys under way.** A deploy still running when the server restarts is marked failed, with `runner disconnected` in its log, even when its new container comes up. Let it finish first, or deploy again afterwards.
- **What changes.** Read the [upgrade notes](#upgrade-notes) below and the release's notes, linked from **Instance version**. A change to who may do what applies as soon as the new server starts.

## From the web app

1. Open **Settings → Instance**. **Instance version** shows the status, the release you run, its channel, and the newest release, which links to its notes.
2. Click **Upgrade to vX** and confirm.

The `instance` runner runs the upgrade on the server, so it keeps going while the server restarts. The section shows a progress bar in three parts, hand off, download and install, and restart, with the current one named under it and the time since the upgrade began. The page reconnects by itself and shows **Up to date** with the release you upgraded from. The `instance_upgrade` MCP tool does the same.

While the new release starts, everyone keeps a view of it. A browser tab already open shows a bar above the page with the step the server is on, such as **Updating the database: 38 of 71 changes**, then offers to reload once the new release serves. Anyone who opens Nexul during the restart gets a page with the same progress instead of an error, and it opens Nexul by itself when the server is ready. A tab opened before an upgrade to the release that brought this shows only the reload offer, and an API call during the restart gets a `503` with a `Retry-After` header.

The button is missing when the instance is a development build, is already on the newest release, or its `instance` runner is offline or busy. The section says which.

When a newer release is out, a download icon beside the sidebar's collapse toggle opens **Instance version**. Hovering it lists what changed. It shows only for someone whose role can update instance settings, the permission an upgrade needs.

Each download is retried a few times, so a release host's brief outage doesn't stop an upgrade. If the upgrade still stops before the restart, the section turns the bar red within seconds, shows the upgrade's error, and its button reads **Try again**. If the new release never came up and the upgrade put the old one back, the section reports the upgrade as failed as soon as the old one is serving again. If the instance is still on the old version after fifteen minutes for any other reason, the section reports the upgrade as failed too. Read the upgrade's output on the server:

```sh
journalctl -u 'nexul-upgrade-*'
```

On a Mac it is in `~/Library/Application Support/nexul/nexul-upgrade.log`, on Windows in `%ProgramData%\Nexul\nexul-upgrade.log`.

## From the server

```sh
sudo nexul upgrade
```

This takes the newest release on your channel (stable, or beta if you installed a beta), checks it against the release's `checksums.txt` and [that file's signature](#signed-releases), and moves every Nexul service on this machine to it. A service already on that release keeps running. `nexul status` shows each service's version afterwards.

Runners on other machines update themselves the next time they connect to the upgraded server (see [Runners](/docs/guide/runners/#updates)). An automations host on another machine moves when you run `nexul upgrade` on that machine. Do that right after the server's upgrade: the server no longer sends an event again when its handler throws, and only an upgraded host repeats an API call that failed in passing, so on an older one a brief outage can end a run as failed. If you run `@otal-labs/nexul-sdk` in a program of your own, update the package at the same time.

## Pinning and rolling back

```sh
sudo nexul upgrade --version vX.Y.Z
```

This installs that exact release, newer or older than what runs now. `vX.Y.Z` is a placeholder. The current version is on the [releases page](https://github.com/otal-labs/nexul/releases). If the rollback crosses a database change, [restore a snapshot](#restoring-a-database-snapshot) too.

## Signed releases

Every release after `v0.3.124-beta` is signed with a key only Nexul's release job can use. The public half is built into Nexul, so each version checks the next one before it replaces anything. This holds for `nexul upgrade`, the upgrade in the web app and the runners' own updates. If the signature is missing or wrong, the upgrade stops, names the file and leaves the version you run in place. There is no option to skip the check.

- **Going back to a release from before signing** works when you name it with `--version`. The command says that the release is unsigned. Runners on other machines keep the version they have and log why, because they only install what they can check. To move one back too, run the same command on its machine.
- **`nexul upgrade` without a version** never goes to an older release. If the newest one is older than yours, it stops and shows the command that names it.
- **"does not match … under any release key this version knows"** on a release you trust can mean that the signing key has changed since your version. Upgrade to an earlier release first, one signed with both keys, then to the newest. The release notes say when that is needed.
- **A mirror of your own**, set with `NEXUL_RELEASE_URL`, must carry `checksums.txt.sig` next to `checksums.txt`.

The signature shows that a release came from Nexul's release job. It doesn't protect against someone who can push to the main branch or a release tag of Nexul's repository, because they could sign too.

To check a download yourself, see [Check a download yourself](/docs/guide/install/#check-a-download-yourself).

## Webhooks to your own network

Integration webhooks and notification destinations post to public addresses unless the Owner allows private-network targets in **Settings → Instance**. An instance that already had an integration posting to a webhook keeps the setting on after the upgrade, so a receiver on your own network or on the same host keeps working; the card shows a warning while it is on. Turn it off once every receiver has a public address. A cloud's metadata address is refused either way. Until the Owner sets it themselves, that covers only those integration webhooks: notification destinations stay public-only, as they were before the upgrade.

Single sign-on and the audit stream are not under that setting: their provider and receiver may stay on your own network. They never reach a link-local address such as a cloud's metadata service themselves; a proxy named in `HTTPS_PROXY` still carries them, as before.

The mail server and the backup bucket are held to the same rule: each may stay on your own network or on the same host, and a link-local address is refused. A mail server entered as `0.0.0.0` is refused too, so before you upgrade, change it to `127.0.0.1` in the email settings.

## Integrations and what their installer can open

An integration's webhook gets only the events the person who registered it may read. From this version on, it no longer gets:

- tickets, docs, stacks and anything else in a project that person can't open;
- meetings;
- another person's sign-ins, passkeys, tokens and approvals, and mail that failed unless that person may read accounts;
- an event about something that was deleted before it could be sent, for example while your receiver was down;
- anything at all once that person's account is disabled or removed.

An integration the instance Owner registered loses the meetings and other people's own things, and keeps the projects. If one goes quiet that shouldn't, have someone who can open what it needs register it again. Deliveries still waiting during the upgrade follow the same rule: `GET /api/integrations/{id}/deliveries` shows one that isn't sent as `dead`, with the reason.

## What happens to the database

Before the server applies a database migration, it copies the database to `data/backups/` in the install directory and keeps the newest five copies. No migration, no copy. These snapshots sit on the same disk as the database; [Backups](/docs/guide/backups/), once you switch them on, copies it off the machine every night.

Some migrations move much of what the database holds, such as every uploaded file or profile picture. Such a migration needs free disk for twice what it moves, beside the copy made first. The server checks for that before it changes or copies anything, and refuses to start without it. The error says what the update moves, how much it takes and how much is free. Free some space and start it again, or run the release you ran before, which still opens the database. When 64 MB or more is moved, the server's log and the page shown during the restart say what is being moved, before it begins.

If the server is stopped or killed part-way through its migrations, the next start carries on from where it stopped and keeps the snapshot it took first, so the newest snapshot is still the database from before the upgrade.

Before it stops the running server, the upgrade has the new release migrate a copy of the database: it reports how many migrations ran and how long they took, and warns about any [database rule](https://github.com/otal-labs/nexul/blob/master/internal/platform/storage/invariants.sql) the migrated copy breaks. If a migration fails on the copy, the upgrade stops there with the migration's name, and the old release keeps serving as if nothing happened. The copy is deleted either way.

`nexul upgrade` then waits three minutes, or three times as long as the rehearsal took if that is more, for the upgraded server to pass its readiness check, `GET /readyz`, which answers only once the server has read its migrated database. A server that shows the web app but can't read its database doesn't pass, and neither does one that crashes within five seconds of passing. When it doesn't, the upgrade goes back by itself: it stops the new server, puts the snapshot back if a migration had changed the database, starts the release from before, and fails naming what went wrong. The database it replaced stays in `data/backups/` as `failed-upgrade-<time>.db` to look into; nothing removes it, so delete it once you no longer need it. The same goes for a backup you downloaded into that folder and for the `before-restore-<time>.db` files a restore leaves: only the snapshots upgrades take there are limited to five. The other services stay on their release throughout. Only when going back fails too does the error give the snapshot folder and the `nexul upgrade --version` command to finish by hand.

If the upgrade itself is cut short, by Ctrl-C, a lost connection or a reboot, run `sudo nexul upgrade` again. It picks up where the last run stopped: it finishes the upgrade, or finishes going back and says so. Within the hour after an upgrade was first started, going back also takes what people wrote on the new release out of service: it is in `data/backups/failed-upgrade-<time>.db`, not in the database that serves again. After that hour, an upgrade whose new server doesn't answer doesn't go back by itself, because people may have used the instance since; the error gives the snapshot folder and the command. A server that is already on the release but doesn't answer is reported as that, not as running.

After the migrations, a server whose database is at least a quarter free space, and at least 64 MB of it, compacts the file before it serves. That gives the disk back after an upgrade that deleted much, and takes seconds per gigabyte. An ordinary restart does the same once the daily clean-up has freed that much, unless the database holds more than 2 GB, or the disk has no room for it or is too slow to finish in about a minute. The log says when a start left the file alone, and why.

One server uses a database at a time. A second one, on another port or in a second container on the same data folder, stops and names the process that has it, and so does a second `nexul upgrade` while one is running. A crash never leaves the database locked.

An older server refuses to start on a database a newer one has migrated. Its error names the snapshot to restore. There are no downgrade migrations: the snapshot is the way back. Everything written after the upgrade (tickets, messages, docs, settings) is not in the snapshot and is gone once you restore it, so roll back as soon as you know you need to.

## Restoring a database snapshot

With the default install directory, `/data/nexul`:

1. Stop the server:

   ```sh
   sudo systemctl stop nexul-server
   ```

2. Move the upgraded database aside, then copy the snapshot in its place. The WAL files go with the upgraded copy, so SQLite doesn't replay them onto the restored one:

   ```sh
   sudo sh -c 'cd /data/nexul/data && mkdir -p rolled-back && mv nexul.db nexul.db-wal nexul.db-shm rolled-back/ 2>/dev/null; cp backups/<snapshot-file> nexul.db; chown nexul:nexul nexul.db'
   ```

   The last command gives the copy to the server's user, which can't write to a file of root's. `rolled-back/` keeps what was written after the upgrade, for when you upgrade again or need to look something up.

3. Install the release you ran before the upgrade, which starts the server again:

   ```sh
   sudo nexul upgrade --version <previous-version>
   ```

Snapshot files are named `nexul-<version>-<time>.db`. The version is the release that took the snapshot just before migrating, so the file holds the database as your previous release left it.

## Upgrade notes

What changes for people and integrations when you upgrade, newest first. Each change applies as soon as the new server starts.

### From v0.3.128-beta or earlier

- **A Mac needs macOS 13 or newer.** Nexul is now built with Go 1.27.5, which no longer supports macOS 12. On an older Mac, update macOS before you upgrade. Building from source fetches Go 1.27.5 through `go.mod`'s `toolchain` line.
- **Checking a backup bucket needs you, signed in.** `POST /api/instance/backups/settings/verify` answers a token with 403, since it makes your instance call the address it is given. Check the bucket on the **Backups** card instead.

### From v0.3.127-beta or earlier

- **The database changes.** Six migrations run at the first start. On 50,000 tickets and 50,000 docs they took about 1.5 seconds with English text and 6 with half of it in Chinese. The release before can't open the changed database: going back means [restoring the snapshot](#restoring-a-database-snapshot).
- **A new token does what its permissions name, and no more.** An integration or automation token with only `workspaces:write` could create roles, for one. Tokens made before this release keep what they could do until you save an integration's permissions again, or make an automation again. A token you make now may need more than one permission for the same call; the refusal names the one missing. A new token of an Owner is not the Owner: it reaches no private channel you aren't in, and none of your paired computers.
- **A deploy stops at a container Nexul didn't make.** If something else on the machine has the stack's name, the deploy says which container is in the way instead of removing it. Deleting the stack leaves it alone too. This starts once the machine's runner has updated itself; an older one still replaces it.
- **A stack that has deployed can't switch between Compose and a single container**, since the old containers kept running. Make a new stack, move the hostname, and delete the old one.
- **DNS records that were there before Nexul stay.** Unexposing a hostname or deleting its tunnel puts such a record back or leaves it, and the page says so. Records Nexul already manages count as made by it.
- **Unhealthy containers show.** A container whose Docker healthcheck fails for two minutes reads **Unhealthy since** on its stack, its watchers get one notice, and a status page says **Degraded performance**. Nobody is paged. This starts once the machine's runner has updated itself. A healthcheck that was always wrong shows up now: fix it or remove it. See [Stack health](/docs/guide/stack-health/).
- **Names stop at 500 characters and texts at 2 MB.** What is longer already stays readable and can be shortened. What arrives by import, sync or mail is shortened and marked.
- **A ticket number is never used twice**, so numbers can have gaps. A ticket moved to another project usually gets a new number there.
- **The inbox leaves out notices of docs and stacks you can no longer open**, deleted ones too. They come back with your access.
- **People in a meeting hear when it moves or is put back on**, in their inbox. An answer to a series now counts for its dates changed on their own too, but answers given before the upgrade don't.
- **Automations get more events.** Among the new ones are `git.pr_synchronized` for a push to an open pull request, and `service.degraded_started` and `service.degraded_ended`. One that listens to `review.checks_changed` also runs once per push, with checks `none`.

### From v0.3.126-beta or earlier

- **Some known errors open once more.** After the upgrade, an error from a hashed bundle file, or with a quoted value, an address or a URL in its message, opens as a new group with a new ticket. The old group stops counting and leaves after 30 days; resolved or archived doesn't carry over.
- **The server's log grows.** Each finished request that failed or was slow writes a line, and one in ten of the others, at most five of either a second.
- **Agents read docs a little differently.** Literal tags in a doc's text come back as `\<u>`, and nested paragraphs keep their blank lines, so an agent's edit has to match freshly read text. A project's docs mirror may push once with files nobody edited, for the same reason.
- **`workspace.member.added` fires for every way into a workspace**, so an automation that listens to it runs more often.
- **You can't disable or remove your own account.** Somebody else who manages accounts does it.
- **Restarted runners tidy up after a killed deploy.** About seven minutes after it starts, a runner removes the second container that an interrupted deploy left beside the one serving.
- **Update `@otal-labs/nexul-sdk`** to 0.1.3 or later in a program of your own that runs automations. Older ones keep working, without the fixes to steps and long log lines.

### From v0.3.125-beta or earlier

- **A new integration or automation does exactly what its permissions name.** Until now a route's address decided: `workspaces:write` made roles and `instance:write` restored a backup, while `roles:write` opened nothing. Now each action takes the [permission](/docs/guide/api-and-tokens/#permissions) the app itself checks for it. Integrations and automations you already have keep doing what they did, no more and no less, until you save an integration's permissions again. A new automation is also sent only the events its scopes cover, as an integration is. A script that creates automations over the API may need to ask for other scopes; the `403` it gets names the missing one.
- **Secrets in Nexul's own lines are blacked out too, and it can't be undone.** A line that says why a run or an agent turn failed, such as "Run failed: …", can repeat a key. Those saved before are masked once, in the background, starting a minute after the new server does, by the same rules as [old runs](/docs/guide/secrets-in-trails/#runs-saved-before-masking). **Settings → Instance → Instance version** shows it working again for a moment, even if it had finished. What people wrote isn't touched, and older backups still hold the old text.

### From v0.3.124-beta or earlier

- **The files table is rebuilt.** The first start copies every uploaded file once inside the database, so that listing a ticket's files no longer reads their bytes. No file changes. It needs free disk for twice what your files hold, beside the usual copy of the database, and Nexul isn't available while it runs: 365 MB of files in a 1.4 GB database took 3 seconds, 1.3 GB took half a minute, and a slow disk takes longer. Afterwards the database file is larger by what the files hold, and later writes use that space. The same start gives it back when it is a quarter of the file and the disk has room. The release before can't read the new table: going back means [restoring the snapshot](#restoring-a-database-snapshot).
- **Profile pictures move to a table of their own.** The first start moves every uploaded picture, which takes about a second for the pictures of a few hundred people, and needs free disk for twice their size. No picture changes. Every signed-in request reads the person's row, so requests of people with a large picture get faster. The release before can't read the new table: going back means [restoring the snapshot](#restoring-a-database-snapshot).
- **Secrets in old runs are blacked out, and it can't be undone.** Runs and agent replies saved before Nexul masked secrets are masked once, in the background, starting a minute after the new server does. Each key with a well-known shape, and each generated secret your instance stores, becomes `[masked secret]` in a run's steps, error, instructions and question, and in the agent's replies; no run, step or message is removed or shortened. Nexul stays usable meanwhile, and a restart carries on where it stopped. **Settings → Instance → Instance version** shows how far it is and what it hid.

  **Older backups still hold the old text**, and so does the copy this upgrade puts in `data/backups/`. Delete them once you no longer need them. [What it leaves as it was](/docs/guide/secrets-in-trails/#runs-saved-before-masking) is listed in the guide.

  For a rough look before you upgrade, this lists runs that hold a common shape of key. The pass itself finds more kinds, and the generated secrets your instance stores:

  ```sh
  sudo sqlite3 -readonly /data/nexul/data/nexul.db "SELECT id, play_label, date(started_at, 'unixepoch') FROM play_trails WHERE activity GLOB '*gh[pousr]_[A-Za-z0-9]*' OR activity GLOB '*Bearer [A-Za-z0-9]*' OR activity GLOB '*PASSWORD=[A-Za-z0-9]*' OR activity GLOB '*PRIVATE KEY-----*';"
  ```
- **A teammate types an answer to your run only while you let teammates steer it.** Someone with `plays:write` still answers a run you started by picking one of the agent's options. An answer in their own words needs **Teammates can steer** on that run, and the agent reads it marked as theirs. See [Answer, steer or stop it](/docs/guide/running-plays/#answer-steer-or-stop-it).
- **Only you mint a paired computer's MCP token.** A token or an agent can no longer mint one, over the API or with `computer_mcp_token_create`, or run a computer's first setup, which mints it: do both in the web app, signed in as yourself. Computers already set up keep their token, and an agent can run setup on them again. A computer whose token you replaced by hand before this release needs you to run its setup once first.
- **No auto play starts on a crash report's ticket, whichever version of Crash intake filed it.** Such a ticket holds text from whoever has the bot's address. Until now one filed before you merged the automation's newer version, under its **Versions** tab, still counted as your team's words. Run a play on it yourself. Tickets for a crashed service, an error rate or a failed check are unchanged.
- **A disabled account starts nothing and notifies nobody.** Disabling or removing an account now ends its yeses to run goals' pieces and switches off the notification destinations it set up; switching the account on again brings neither back. Accounts disabled before this release count too: their destinations stop with the upgrade, and nobody gets a notice for those. If a team relies on one, open **Configuration → Notifications** and switch it on yourself, which makes you its owner.
- **What people who left a workspace still held there is deleted.** The upgrade deletes, once and for good, the rules that name someone on a project, doc, folder, stack, play or channel of a workspace they are not a member of, and their places in its private channels. Before, someone removed and added again got those back. Members keep everything, also in an archived workspace, and so do roles, open invitations, direct messages and rules on machines and computers. A rule that denies goes too: if you denied something to someone before adding them to the workspace, set it again once they are in it. Only the [database snapshot](#restoring-a-database-snapshot) from before the upgrade brings any of it back. To see how much would go, count first; this only reads, on the running instance (`sudo sqlite3 -readonly /data/nexul/data/nexul.db` with the default install directory):

  ```sql
  WITH gone AS (
    SELECT o.deny FROM permission_overwrites o JOIN workspaces w ON w.id = CASE o.resource_type
      WHEN 'project' THEN (SELECT p.workspace_id FROM projects p WHERE p.id = o.resource_id)
      WHEN 'folder' THEN (SELECT p.workspace_id FROM doc_folders f JOIN projects p ON p.id = f.project_id WHERE f.id = o.resource_id)
      WHEN 'doc' THEN (SELECT p.workspace_id FROM docs d JOIN projects p ON p.id = d.project_id WHERE d.id = o.resource_id)
      WHEN 'stack' THEN (SELECT p.workspace_id FROM stacks s JOIN projects p ON p.id = s.project_id WHERE s.id = o.resource_id)
      WHEN 'play' THEN (SELECT l.workspace_id FROM plays l WHERE l.id = o.resource_id)
      WHEN 'channel' THEN (SELECT c.workspace_id FROM conversations c WHERE c.id = o.resource_id) END
    WHERE o.target = 'person'
      AND NOT EXISTS (SELECT 1 FROM workspace_members m WHERE m.workspace_id = w.id AND m.user_id = o.user_id)
  )
  SELECT
    (SELECT COUNT(*) FROM gone) AS rules,
    (SELECT COUNT(*) FROM gone WHERE deny <> '[]') AS rules_that_deny,
    (SELECT COUNT(*) FROM conversation_participants s JOIN conversations c ON c.id = s.conversation_id
      WHERE c.private = 1 AND c.kind IN ('channel', 'voice_channel')
        AND NOT EXISTS (SELECT 1 FROM workspace_members m WHERE m.workspace_id = c.workspace_id AND m.user_id = s.user_id)) AS private_channel_seats;
  ```
- **An integration hears only the kinds of events its permissions cover.** One that may read only tickets no longer gets events about docs, deploys, sign-ins or anything else, though it is still subscribed to them. After the upgrade, look at **Settings → Connectors → Integrations**: an integration that lost something reads **not sent** in its row, and **… → Events** names each event with the permission it needs. The Owner, or whoever added it, gives it that permission under **… → Permissions**, and the next event arrives; what it missed meanwhile is not sent again. See [Integrations](/docs/guide/api-and-tokens/#integrations-and-outgoing-webhooks).

### From v0.3.123-beta or earlier

- **Priority labels set the priority.** A ticket with no [priority](/docs/guide/docs-tickets-and-board/#tickets) and a `priority:urgent`, `priority:high`, `priority:medium`, `priority:normal` or `priority:low` label gets that priority, once, during the upgrade (`medium` becomes Normal, and the highest wins when a ticket has several). A ticket that has a priority keeps it. The labels stay, so views, filters and automations that name them work as before. Each change is in the ticket's history as made by a Nexul upgrade; nobody is notified, no automation runs, and the ticket's updated time doesn't move. Boards sorted by priority, and agents taking the next ready ticket, follow the new priorities.

  To count the tickets it will change, by label, before you upgrade:

  ```sh
  sudo sqlite3 -readonly /data/nexul/data/nexul.db "SELECT lower(trim(l.label)), COUNT(DISTINCT t.id) FROM ticket_labels l JOIN tickets t ON t.id = l.ticket_id WHERE t.priority = 0 AND lower(trim(l.label)) IN ('priority:urgent','priority:high','priority:medium','priority:normal','priority:low') GROUP BY lower(trim(l.label));"
  ```

### From v0.3.111-beta or earlier

- **An action on a ticket, a memory or a channel needs the right to read it.** A Read Deny on tickets or memories in a project, or on a channel, now takes that area's Write, Delete and Post with it, as it already did for docs: a person denied Read on a project's tickets no longer edits, files or deletes them there. Nothing is rewritten.
- **Read members and invites, and Read roles, now hold.** A role without **Read members and invites** (`members:read`) no longer gets the workspace's member list with each member's role and the open invites, even with **Manage members**; a role without **Read roles** (`roles:read`) still sees every role's name but not what it grants, over the web app, the API and MCP. An integration or automation token needs those scopes to read them. The shipped role templates hold both; a custom role that lacks them needs them given. The people list, the @ picker and the assignment pickers are unchanged.
- **An action on a doc needs the right to read it.** Anyone with a Read Deny on a project, a doc folder or a doc loses Write, Lock, Delete, Threads, Publish and Clone there too, and a folder whose Read is denied to them leaves their folder list. Nothing is rewritten: lifting the Deny gives it all back. See [People and access](/docs/guide/people-and-access/).
- **A play run's own token neither creates nor reads credentials.** During a run, the agent can no longer call a tool that makes or shows one, because it would outlive the run: `automation_create`, `automation_token_create`, `botwebhook_list`, `botwebhook_create`, `botwebhook_update`, `error_group_list`, `error_group_update`, `host_create`, `computer_mcp_token_create` and `invitation_create`. A person uses them in the web app or with their own token. A paired computer's token is unchanged.
- **Built with Go 1.26.12.** It fixes advisories in Go's HTTP server and multipart parsing that Nexul's code reaches, and sign-in through an identity provider moves to go-jose 4.1.6. Nothing to do on an installed instance. Building from source fetches Go 1.26.12 through `go.mod`'s `toolchain` line.
- **An imported or synced ticket is a stranger's.** A ticket an import or a GitHub issue sync brought in counts as a stranger's text even with no comment: no auto play starts on it and no token runs a play on it. A person starts one from their own device, in the web or phone app.
- **A collaborative doc keeps only its newest editor snapshot.** The upgrade deletes every older one, which nothing read (on one long-lived instance, 690 MB of a 1.7 GB database), and takes a few seconds. The server then compacts the file before it serves, so the disk gets the space back.
- **A body past its cap is answered 413.** A request body larger than its route takes now answers `413 Payload Too Large` before more of it is read, where some routes used to read it all and answer `400`. Routes that take no sign-in accept 64 KiB, JSON bodies elsewhere 32 MiB, the GitHub webhook 25 MiB and the LiveKit webhook 1 MiB. Mail, CI reports and the intake form keep their own caps. A script that sends larger bodies needs to split them.
