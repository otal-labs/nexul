# A template database's dumps are made in its container, and a restore is swapped in

Builds on ADR 0146, ADR 0229, ADR 0309, ADR 0361 and ADR 0370.

A team could put Postgres or MariaDB beside its app from a template, and nothing backed it up.

Decision: a stack made from either template has a Database tab: a dump every night, off until switched on, a restore, and the
connection string. Nexul does not become a managed-database product: no restore to any minute, no copies for previews, no
version upgrades (decided 22 December 2026).

**A dump is good or it is not there.** The machine's runner runs the database's own tool inside its container, as a job's
command is (ADR 0361), and writes what it prints, packed, to a file with a name of its own. The file gets the dump's name only
when the tool ended with 0 and the file, read back from the disk to its end, unpacks and closes with the line the tool ends a
whole dump with. `psql` ends well on a dump that stops half way, so the same check runs again before every restore, with the
checksum the dump had. A dump with no table in it is a failed one: a database that was wiped would otherwise push every good
dump out, a night at a time. A MariaDB table that keeps its history is dumped with it, where
the release can (10.11 and later). A MariaDB view that a migration broke stops `mariadb-dump`, so it is left out and the dump says so.

**Where they go.** On the machine, in `stacks/<slug>/dumps` under its stack root, which survives a mistake and not the disk; the
page says so while that is all there is. When the instance has a backup bucket (ADR 0229) each good dump is copied there as well,
through the server and never stored on it, under `databases/<instance id>/`: outside the instance's own backups, their list and
their retention. The upload fails at its last byte unless the checksum holds. A dump that does not reach the bucket is still
good, and is told of like a failed one. Neither place encrypts: whoever reads the machine's disk or the bucket reads the data.

**Bounded, and never the last one.** The newest 7 nightly ones stay, 1 to 30 by choice, as many made by hand and the 3 newest made
before a restore. Each kind counts alone, since a token may back up now, and seven of those would otherwise push a week of nights
out. The newest good one always stays, and so does the newest one the bucket has, or a bucket that stopped working would lose its
last copy to newer dumps on the database's own disk. Newest is by the order they were stored, not by the clock, which can go back. A dump is at most 50 GB, and stops before it leaves the disk under 1 GB free, since a
full disk stops the database.

**The night.** Between 03:00 and 04:00 UTC, each stack at a minute of its own. A machine that is away is backed up as its runner
connects, however late, so one that is off every night still has backups; its people are told once an hour has passed. A dump or a
restore still going when the next is due stands for it. One that a deploy cut off runs once more ten minutes later, and only that
one's end is told. A stack that was moved and not deployed yet is backed up where its
containers still are.

**A restore replaces nothing until its last step.**

1. The dump is loaded into a database beside the real one, `nexul_restoring`, while the app goes on.
2. What the real one holds is dumped, and a restore ends here when that fails. A database that is gone or empty has nothing to dump.
3. The two are swapped. Postgres renames both databases in one transaction. MariaDB cannot rename a database, so its tables move in
   one `RENAME TABLE`, which it does whole or not at all; triggers, views, routines and events cannot move, so they are read out
   first and put in after, and the tables move back if that fails.

Before step 1 the disk the database itself is on has to hold the size the database had when it was dumped, a fifth more, and 1 GB.

**A swap that breaks off is never called untouched.** A stopped container, a kill for memory or the ten minutes running out can end
the script on either side of its rename. The restore says the data from before is still there only when the script says so, with an
exit code nothing else gives, or never ran. Everything else says the database may hold either or some of each, and names the dump
made just before by its time. Each swap sets the old data aside under the name of the dump just made of it, `nexul_replaced_<id>`,
and removes it only when it ended well, so no later restore can remove what a broken one left; that dump stays as long as it does.
After every restore, and again once a runner that was away is back, the machine is looked at: a load's half goes, and a set-aside
database is shown with its size until a person removes it. A look that fails waits a minute, then twice as long each time up to an
hour, since a container somebody stopped may stay stopped.

A killed runner leaves its script going in the container. So a load, a swap and a look take a lock there that goes with their
process, a swap counts as done only once the old data is in the database set aside, and it never goes back without that.

A swap ends every connection to the database. What apps write between steps 2 and 3 is in neither copy, and the dialog says so and
names the stacks that use the database. A dropped connection stops every step but the swap, which the runner finishes by itself;
what the server cannot know then, the restore says. A deploy of the stack is refused during a restore, and the other way round.

**Who.** Backing up takes the rights of a job: stacks:write, deploys:write and Deploy to on the machine, and while a
stack was moved and is not deployed there yet, on the machine it still runs on too. A restore takes those and a
person on their own device who types the stack's name; no token and no tool offers it, for ADR 0229's reason. A token may switch
backups on and keep more; switching off and keeping fewer lose dumps, so they are a person's too.

**The password.** The scripts read it from the container's own environment, so it is in no command line, frame, event, log or row.
What a database says of a failure is kept to its error lines, since a client prints the statement, rows included, beside them;
those take stacks:logs, and events carry Nexul's words alone. The connection string goes to a person on their own device who
is sent the stack's environment values today, stacks:write: never to a token or a tool. There are two: containers reach the database by name on its Docker network, and
anything else through `HOST_PORT`. Handing it to an app writes it to the app's environment and puts the database on the app's
network, with a deploy of the database if it was not there; the app is deployed by whoever ships it.

**What goes away.** A deleted stack's dumps stay 30 days, and the delete says how many and where. A dump made on a machine the stack
has left is brought from there or from the bucket. Once a repository takes the template's place the database keeps its backups.

**An older runner** does not know `database_dump` and is refused with a reason; the scripts travel in the frame, so another kind of
database needs no new runner.

Rejected: a job with a dump command, which cannot tell a cut dump from a whole one or load one back; copying the volume, which is not
a dump of a running database; restoring over the live database, which leaves neither the old data nor the new when it fails; signed
bucket links for the runner, which put the bucket's address on every machine and stop at 5 GB.

Decided 2026-12-22. User guide: `website/src/content/docs/docs/guide/databases.md`.
