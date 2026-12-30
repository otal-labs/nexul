---
title: Backups
description: Back the instance database up to S3-compatible storage every night, keep the newest few, and restore one from the web app or the server.
sidebar:
  order: 3
---

Everything an instance holds (docs, tickets, chat, attachments, settings) lives in one database file. A **backup** is a checked copy of that file in a bucket you own, taken every night. Backups are off until you switch them on.

Stack volumes and the databases your own stacks run are not part of it. A PostgreSQL or MariaDB made from a template has [backups of its own](/docs/guide/databases/), which are copied to the same bucket once one is set.

## What you need

A bucket on any S3-compatible storage, and an access key that can list, read, write and delete objects in it. Give each instance its own folder.

## Who can read a backup

A backup is the whole database as a plain file. Nexul does not encrypt it. Anyone who can read the bucket can read every doc, ticket, message, upload and account email in it, with SQLite or by restoring the file into an instance of their own.

Two things in the file are not usable as they are: sessions and tokens are stored hashed, and sealed secrets (connector and sign-in secrets, stack environment values, the bucket's own key) need the instance's `auth-secret` file, which is never part of a backup.

A backup made before the upgrade that [masks old runs](/docs/guide/secrets-in-trails/#runs-saved-before-masking) still holds any key those runs printed.

So treat the bucket like the server's disk: turn on its encryption at rest, keep the access key to this instance, and give read access to nobody who should not read everything.

## Switch it on

In **Settings → Instance → Backups**, click **Set up a bucket**:

1. Enter the **Endpoint**, the storage's `https://` address, such as `https://s3.example.com`. `http://` works only for storage on the same machine. The storage may be on your own network; a link-local address, such as a cloud's metadata service, is refused.
2. Enter the **Bucket** and, if the bucket is shared, a **Folder** inside it, such as `nexul/production`. **Region** can stay blank unless your storage needs it.
3. Enter the **Access key ID** and the **Secret access key**. A [secret reference](/docs/guide/external-secrets/) such as `op://vault/item/field` is read from your secrets manager. The secret key is stored sealed and never shown again.
4. Click **Verify**. Four checks run against the bucket, one for each thing the key must be allowed to do: list the folder, upload a file, download it again, delete it. A check that fails says what the storage answered. Nothing is saved yet.
5. Click **Confirm** once every check is green. Backups the folder already holds appear in the list as **Found**.

Then, on the card:

1. Set **Keep** to how many backups stay in the bucket, from 1 to 365. The default is 7.
2. Turn on **Back up every night** and click **Save**.

The first backup runs within an hour, then every night at 02:00 UTC. A night the server was down for is made up when it starts. **Back up now** takes one at once.

## What a backup is

The server takes a consistent copy of the database while people keep working, opens the copy and runs SQLite's integrity check on it, and only then uploads it. A copy that fails the check is not uploaded, and the backup is marked **Failed**.

Each backup is one object named `nexul-<instance>-<version>-<time>.db`, an ordinary SQLite file you can download with any S3 tool. `<instance>` is eight characters made when the bucket is first saved, and every backup this instance writes carries them until it is restored or its backup settings are removed and saved again; either makes a new id. Its checksum is stored with it.

After each completed backup, the oldest of this instance's own backups beyond **Keep** are deleted from the bucket. Nothing else is ever deleted: not other files in the folder, and not a **Found** backup, which is one this instance does not count as its own: another instance's, every backup from before a restore (a restored instance starts over as a new writer), and those written before the backup settings were removed and saved again. Delete those yourself when you no longer want them.

Saving another bucket, folder or key ends a backup that is running, which is then marked **Failed** with that reason: click **Back up now** to take one to the new place. While a restore runs, the save is refused and works once the restore has finished. An upload or a download of which nothing moves for five minutes ends by itself.

A failed backup puts a notice in every Owner's inbox. It is not tried again until the next night; fix the cause and click **Back up now**.

## Restore from the web app

A restore replaces everything in the instance with one backup. Whatever changed after that backup was taken is no longer in the instance: tickets, messages, uploads, sign-ins.

1. In the backups list, click **Restore** on the backup.
2. Read what will happen, then type the backup's name and click **Restore this backup**.

The server downloads the copy and checks it: integrity, checksum, and that its schema is not newer than the server. Nothing has changed yet, and a copy that fails is refused with the reason. Then the server stops, its service starts it again, and the start swaps the copy in before it opens the database. Expect under a minute of downtime; the page reconnects by itself.

An installed server is started again by its service. A server you run by hand, or a container with no restart policy, stays down after it stops: start it again yourself, within the hour. A checked copy that waits longer than an hour for that start is dropped, the database is left as it was, and every Owner is told.

The database from before the restore is not deleted. It is moved to `data/backups/` in the install directory as `before-restore-<time>.db`, and can be [restored the same way](#restore-from-a-file). Nexul never deletes it, and it is as large as the database, so remove it once you are sure of the restore.

### Who can restore

Restoring needs **Restore the instance from a backup** (`instance:restore`), a permission the instance Owner holds. Changing the backup settings does not include it. To hand it to someone else, give a role it on the role's **Instance** tab.

The card is not the only way in:

- A [personal access token](/docs/guide/api-and-tokens/) of someone who holds the permission can call the same route, `POST /api/instance/backups/<id>/restore`, with the backup's name as `confirm`. Keep an Owner's tokens as closely as the Owner's sign-in.
- Anyone who can run commands on the server's machine can run `nexul server restore`, make an Owner's sign-in link with `nexul server owner-link`, or replace the database file outright. That includes whoever may [run commands on that machine](/docs/guide/runners/) through Nexul.

## On the phone

The [phone app](/docs/guide/phone-app/) shows the same status under **Backups**, in **All** in the menu, to whoever may read the instance's settings. First comes how backups stand: on, off, or that the last one failed, with when the next one runs. Below are where a restore stands, how the newest backup went, the bucket and how many are kept. It updates as a backup starts and ends. A backup or restore notice in the inbox opens it with the notice's title. It also says when a [proposed change](#approve-a-proposed-change) waits. Reading and approving it, changing the settings, **Back up now** and restoring stay on the web.

## With an agent

Over the [MCP server](/docs/guide/mcp-server/), `instance_get` returns the backup settings and the newest backups, and `instance_update` takes a `backups` object with `run_now` to start a backup or `remove` to delete the settings. No tool restores a backup. A restore replaces everything, including the sign-in the agent acts under, so it stays a person's decision on the card or the server.

### Approve a proposed change

An agent can also fill in where backups go, how many are kept and the nightly switch: `instance_update` with those fields in `backups` leaves a **proposal**. Nothing changes until you approve it. Until then Nexul doesn't call the proposed address, read the key or start a backup.

1. A notice in your inbox says a change waits. It goes to every Owner and to the person whose token proposed it.
2. In **Settings → Instance → Backups**, compare each proposed value with the one saved now. Check the **Endpoint** and **Bucket** first: every backup holds the whole database. A `␣` stands for a space.
3. Click **Approve** to run the four checks and save it, or **Dismiss** to drop it.

Approving takes someone who may change the instance's settings, signed in to the web app as themselves. If the proposal or the settings changed since you opened the page, the approval is refused and the card shows the new values. It is also refused when the token that proposed the change was revoked, or its person may no longer change these settings: the card says so, and you can only dismiss it. Restoring a backup drops a waiting proposal.

The secret access key in a proposal must be a [secret reference](/docs/guide/external-secrets/) such as `op://vault/item/field`. A key in the clear is refused and not stored. Proposed values take plain ASCII only, so give a 1Password vault or item with other letters in its name by its ID. One proposal waits at a time, and a newer one replaces it. A token that [asks before some tools](/docs/guide/mcp-server/#ask-before-a-risky-call) can't propose one.

## Restore from a file

On the server, with a backup you downloaded from the bucket, or a file from `data/backups/`:

```sh
sudo nexul server restore /path/to/nexul-<instance>-<version>-<time>.db
```

It checks the file, asks you to type `restore`, stages the copy and restarts the server, which swaps it in. `--yes` skips the question. A file that is not a Nexul database, or one from a newer release, is refused and nothing changes. The database it replaces is kept as `data/backups/before-restore-<time>.db`.

If the server is stopped while it swaps the copy in, its next start finishes the swap. Until then, a second restore is refused. If the server finds no database where its own should be, but one in `data/backups/` that a restore or an upgrade set aside, it doesn't start empty: its log names the file, and `sudo nexul server restore` on that file puts it back.

If `data/backups/` is on another disk, that disk needs room for one more copy of the database, and the restore is refused before anything changes when it doesn't have it.

## After a lost machine

1. [Install](/docs/guide/install/) Nexul on the new machine, the same release or a newer one.
2. Put the old machine's `data/auth-secret` file in the new `data/` directory if you still have it, and restart the server. Connector and sign-in secrets, stack environment values and the bucket's own key are sealed with it. Without it the restore still works, and those values have to be entered again. The server's log names each of them once a start. Until they are, each reads as not set or not connected, single sign-on is off, and people sign in with a [passkey](/docs/guide/people-and-access/). An Owner without one gets in with `sudo nexul server owner-link`, run on the new machine once the backup is restored: it prints [a sign-in link](/docs/guide/people-and-access/#when-an-owner-cant-sign-in) that works once. Signed in, the Owner enters the GitHub App's client secret again under **GitHub sign-in**, which shows with the other sign-in providers in Settings while that secret is missing. Booking pages with a bot check take no bookings until Turnstile is connected again.
3. Download the backup from the bucket and run `sudo nexul server restore` on it.
4. The restored database knows the old machine's bundled runner and automations host, not the ones this install enrolled, so both show as offline. Remove the two named `instance` in Nexul, then run the install command again: it enrolls this machine's own in their place.

The restored instance writes under a new id and lists every earlier backup as **Found**. So the same steps are safe as a drill on a second machine while the original still runs: neither overwrites nor deletes the other's backups, even in one folder.

Restored without the old `auth-secret`, a stack's environment variables and branch rules read as empty. What runs goes on running, but the stack can't be deployed, and its logs and shells stay closed because its values can't be masked, until its variables are entered again on its Environment page. Automations wait, and miss no event, until each secret marked on the **Secrets** tab of the Automations page is replaced or deleted. A Cloudflare tunnel's token is fetched again when its cloudflared is next set up.

For a stack that needs no variables any more, add one on its Environment page, leave it blank and save. It then deploys with none.

A gateway or exposure that was [on trial](/docs/guide/topology-and-dns/#changes-on-trial) when the backup was taken counts as kept in the restored instance, whose own countdown would otherwise undo a change someone has kept since; its audit log has a row for each. Delete it there if you don't want it. Other work that was waiting in the backup, such as webhook deliveries and mail, still goes out from the restored instance. So does the removal of a deleted stack's containers, once a runner on its machine connects.

## Stop or remove

Turn off **Back up every night** to stop the schedule and keep the settings. **Remove settings** deletes the bucket's address and keys from the instance and clears the list. The backups stay in the bucket, and saving the same bucket again lists them.
