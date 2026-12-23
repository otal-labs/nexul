---
title: Databases
description: Back up a PostgreSQL or MariaDB stack every night, restore a backup, and give an app its connection string.
sidebar:
  order: 7
---

A stack made from the **PostgreSQL** or **MariaDB** [template](/docs/guide/creating-stacks/) has a **Database** tab, with its backups and its connection string. Other databases, and ones you wrote a compose file for, don't have it. Nexul doesn't restore to a chosen minute, copy data for previews or upgrade a database's version.

## Back it up every night

Switch on **Back up every night**. It is off until you do. The backup is a dump made by the database's own tool while the database runs, between 03:00 and 04:00 UTC, and it covers the one database named in the stack's environment.

- **Keep** is how many nightly ones stay: the newest 7 unless you choose otherwise, 30 at most. As many made by hand stay beside them, so backing up often never pushes a night out. The oldest go after the next good one.
- **Back up now** makes one at once.
- A machine that is off at night is backed up as soon as it is back. A backup that a deploy cut off is tried once more ten minutes later.

Each backup is read back to its end before it counts. One that was cut off, or whose tool failed, is marked **Failed** and removed, and the good ones before it stay. So is one of a database with no tables, so that a database wiped by mistake never replaces your backups.

When a night fails or is missed, the people watching the stack get one notice, and none for the nights that follow until a backup succeeds again.

### Where the backups are

On the machine the database runs on, in `stacks/<stack>/dumps` under its stack root. **That protects you from a mistake, not from a broken disk.** When an Owner has set up a [backup bucket](/docs/guide/backups/) for the instance, each new backup is copied there too, under `databases/`. One that couldn't be copied is marked **Only on its machine**.

Backups are not encrypted. Whoever can read that folder or the bucket can read everything in them.

A backup stops before it fills the machine's disk, and is at most 50 GB.

## Restore a backup

Choose **Restore** beside a backup, read what will happen, and type the stack's name. Then:

1. The backup is checked and loaded beside the live data. Apps go on working. The database's disk needs room for both, and the restore stops here if it has less.
2. What the database holds now is backed up, and joins the list as **made before a restore**.
3. The two are swapped. **Every open connection ends.** An app that reconnects by itself is back within seconds; restart one that doesn't.

If anything fails before the swap, the database stays as it was, and the page says what went wrong. To undo a restore, restore the backup it made first.

What apps write between steps 2 and 3 is lost. On a large database that can be minutes, so stop the apps first if it matters. The dialog names the stacks that use the database.

- Only a person signed in to the web app can restore: not a token, and not an agent. It takes `stacks:write` and `deploys:write` on the stack and **Deploy to** on its machine, as backing up does. While a stack you moved is not deployed on its new machine yet, that means the old one too.
- The stack can't be deployed during a restore.
- If the last step breaks off, because the container restarted or the machine's connection dropped, Nexul can't know which data is in place, and says so. Look at the data. The backup made just before is there if you need it, and the page names its time.
- After such a break the data from before may still be on the server as a second database, `nexul_replaced_` and eight characters. The tab shows it with its size, no backup or restore touches it, and **Remove it** deletes it once you don't need it.
- PostgreSQL's database settings are kept, but permissions given on the database itself with `GRANT … ON DATABASE` are not.
- A MariaDB table with system versioning is backed up with its history on MariaDB 10.11 and later, which the template is; an older release keeps only the current rows.
- A MariaDB view that no longer works, because a column it reads is gone, is left out of a backup, which says which one.

### Load one by hand

A backup is ordinary SQL, packed with gzip. To load one anywhere, for example after a stack was deleted:

```sh
gunzip -c shop-db-20260102t030400-1a2b3c4d.sql.gz | docker exec -i <container> sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB"'
```

For MariaDB, end it with `sh -c 'MYSQL_PWD="$MARIADB_ROOT_PASSWORD" mariadb -uroot "$MARIADB_DATABASE"'`.

## Connect an app

**Connect an app** puts the connection string into an app's environment as `DATABASE_URL`, or a name you choose, and puts the database on the app's Docker network. If it wasn't on that network, it is deployed right away and its connections end for a moment. Then deploy the app, so it reads the new variable.

The app has to be a stack of the same project on the same machine. A database joins one app's network, so a second app has to share it. [Branch copies](/docs/guide/branch-deploys/) of the app take its environment, so they use the same database unless their rule sets another.

### The string itself

**Show** reveals it to anyone who may read the stack's secret values, those with `stacks:write`, signed in to the web app. A token or an agent never gets it.

- **From containers on the same machine**: works on the network the card names.
- **From outside the machine**: only once `HOST_PORT` is set in the stack's environment and deployed. That opens the port to everyone who can reach the machine, and the connection isn't encrypted by itself. Put the machine's address where the string says `MACHINE_ADDRESS`. A [hostname](/docs/guide/topology-and-dns/) can't be used, since those carry web traffic only.

If you change the password, change it in the database, in the stack's environment, and in each app.

## When the stack changes

- **Moved to another machine**: Docker volumes don't move, so the database starts empty there. Backups made before the move can be restored on the new machine, from the bucket or from the old machine while it is connected. [The old database is stopped](/docs/guide/creating-stacks/#move-a-stack-to-another-machine) once the new one is healthy; start its container again to read it.
- **Deleted**: its backups stay for 30 days, and the confirmation says how many and where. Then they are removed.
- **Given a repository**: backups go on, as long as the compose file keeps the service's name.

## For agents

`stack_get` returns `database` with the setting and the newest backups. `stack_update` takes `database` to switch backups on, keep more, back up now, or connect an app. Switching backups off, keeping fewer and restoring are a person's to do. `stack.database_backup_failed` and `stack.database_restored` tell an automation.
