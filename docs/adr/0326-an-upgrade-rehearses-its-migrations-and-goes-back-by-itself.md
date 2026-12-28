# An upgrade rehearses its migrations and goes back by itself

Until now a failed upgrade ended at an error message. The server migrated its database at start, one transaction per
migration; when one failed, the server stopped, and `nexul upgrade` printed the snapshot folder and the command that
goes back. Until someone ran it, the instance was down: the database stood part-way between two releases, and the
older release refuses a schema newer than it knows. The data was always safe (a snapshot is taken before the first
migration, and a start cut short finishes from it), but getting back to a serving instance needed a person at the host.

`nexul upgrade` now does three things around the server's swap. It refuses to start without room for three copies of
the database: the snapshot, the rehearsal's and the compaction's. It downloads the new server beside the running one
and runs `nexul-server rehearse`, which copies the live database with `VACUUM INTO`, applies the pending migrations to the copy
with the same code the start runs, checks the copy against `invariants.sql` (ADR 0325), and deletes it. A failure
there stops the upgrade before anything is stopped. And when the new server still does not answer within the health
wait, or never answers for five seconds on end as one process (a crash loop answers now and then), it removes the service, runs the new release's `nexul-server rollback`, which puts the snapshot back only when
the database has moved past it and keeps the replaced file as `failed-upgrade-<time>.db`, puts the previous binary
back and starts it.

Why the rehearsal runs the new release's binary and not the CLI: only that binary knows its migrations, and the CLI
stays free of SQLite. A release from before rehearsals answers `help` without the word, and is let through as before,
so a downgrade with `nexul upgrade --version` still works. Why invariants only warn: a rule broken before the upgrade
(a long-lived instance had two) must not block the upgrade whose migration repairs it; a migration's broken foreign key still
fails the rehearsal, as it fails the start.

Why `rollback` decides from the snapshots: the upgrade marker names the snapshot of a start cut short and how many
migrations it held, but a start clears it once its migrations commit, and a new server can fail after that (seen on a
test box: the old release then refused the migrated database). So the CLI also passes `--since`, the time it started
the new server, and `rollback` takes the newest snapshot this release's start took since then. Either way it swaps only
when the database holds more migrations than the snapshot: a database level with it was never migrated by this upgrade
(the new server failed before its first migration), so nothing is swapped and no row written since is lost. A release
from before rehearsals has no `rollback`, so the CLI leaves such an upgrade as it always did and names the way back.
A restore clears the marker, which otherwise names the replaced database's snapshot. So does every start with nothing to
migrate: a marker left by a kill just after the last migration would have the next upgrade go back to this one's
snapshot.

A rollback killed between setting the database aside and putting the snapshot in its place leaves no database at the
path. The next start, or the next `rollback`, finishes it from the copy already beside the database.
`TestDatabaseFiles_KilledAtAnyStep_LoseNoDatabaseAndStartAgain` kills a start, a restore and a rollback before every
system call that changes a file, and again while the next one recovers.

The instance's upgrade record turns failed when the release it left starts again. A restart of that release while the
upgrade is still rehearsing does the same, so a start on the release the upgrade went to completes a failed record.

The server also compacts its file after a start that applied migrations, when free pages are a quarter of it and at
least 64 MiB. Migration 0267 frees 690 MB of a 1.7 GB database, which SQLite would otherwise keep as free pages.

Amended: any start compacts, not only one that applied migrations. The daily purge frees space as well, and it runs
after the start's compaction, so those pages stayed until the upgrade after next. What waits for a server to answer
does not know that a start takes longer: the installer gives it three minutes, and only an upgrade's wait is sized by
its rehearsal. So a start that upgrades nothing leaves a database alone that holds more than 2 GB, and gives up copying
after a minute, which takes the rewrite back whole. The log and folding it back can't be cut off, so it first times about
a second of flushed writes, and leaves the database alone when twice what it holds would not be written in that minute.
Neither the systemd unit nor the image sets a limit of its own. Every start checks first that the disk has room for the
copy, for the log beside the database and for 1 GB more. The copy goes to a folder beside the database, not to SQLite's
own choice, since `/tmp` may be memory that a container's limit counts; the server uses SQLite's choice again before it
serves. A file in the backups folder marks a try until it has done its work, so one that was killed, that failed or that
found the disk too slow is not begun again for a week, or until the next upgrade. A disk that is fast for a second and
slow afterwards, such as a cloud disk with burst credits, can still hold a start for minutes, and the start then
succeeds. None of this fails a start: each reason is one line in the log.
`TestDatabaseFiles_KilledAtAnyStep_LoseNoDatabaseAndStartAgain` kills such a start before every system call that
changes a file.

Answering means passing the readiness check, `GET /readyz`, not serving the web app: `GET /` proves only that pages
render, so a release whose migrated schema breaks ordinary reads would count as up and never roll back. `/readyz`
answers 200 once every migration the binary embeds is recorded and one row of each core table (users, workspaces,
projects, tickets, docs, messages) reads back in the columns the binary expects, and 503 with a fixed reason
otherwise. It takes no sign-in, writes nothing and names no table, row or error, so a stranger learns only whether the
server is ready. Only `{"ready":true}` counts: a release from before the check serves its web page at `/readyz` (or a
404), and is held to `GET /` as before, so a downgrade with `nexul upgrade --version` still works; `nexul install`
waits on the same check. `/readyz` stays outside the public gate (ADR 0255): the gate's instance-wide ceiling could
refuse the upgrade's own probe and roll back a good release, and what a stranger gets is a few indexed one-row reads
and a yes or no, no more than `GET /api/about` tells.

Rejected: rolling back inside the server at its start. It would cover a failed migration but not a server that migrates
and then never answers, and it would have the release that failed decide what to keep. Also rejected: staging the
snapshot through the restore path (ADR 0229). A restore gives the database a new instance id for a drill on a second
machine, which a rollback on the same machine must not do.

**Run again after it was cut short.** An upgrade that Ctrl-C, a dropped connection or a reboot ends is finished by
running the command again, so nothing may say a step is done before it is. A unit's record is marked pending until its
service has restarted on it. The server's record names the release before until the new one answers, and the binary
before stays beside it as `.previous`. The next run works out where the last one stopped from those files and from the
release the running server says it is (`GET /api/about`), not from the record: a server that answers as the binary in
place only lacked its record; any other is upgraded over, and goes back to the release before if it fails. Going back
renames `.previous` to `.going-back` first, so a rollback that was cut short is finished and not started over.

`rollback` therefore takes, of the snapshots since the upgrade first began, the one with the fewest migrations, and the
marker's only when there is none: an upgrade cut short and then made again to a later release leaves a snapshot for
each, and the release before opens only the first. Only the names an upgrade gives its own snapshot count, by the time in
the name: a backup downloaded into the folder is none of its snapshots, however new the file is.

An upgrade first started more than an hour ago does not go back by itself. The person may have given up on a slow
migration that then came up, and people may have worked on it for days; going back would put their work aside. The
error says how to do it by hand, and the binary before is kept. The same hour holds for a rollback that was cut short,
unless the release before can open the database: then it was put back already, and only the binary is missing. An
install that ends with a server answering forgets both files, so no later upgrade takes up an old one.

Wherever the error sends a person to do it by hand, the server's record names the release in place without its `v`.
An installer told to install the release its record names calls the server already done, and the ones released before
this look no further.

Not covered: a downgrade after a successful upgrade, and an upgrade without downtime.

Decided: 2026-12-11

Amended: the references are checked in the first and the last pending migration, not after each. A check reads every
reference in the database. Memory that holds what it reads makes that half a second for 2 GB; memory that doesn't reads
it from the disk again each time, and an upgrade took one check per migration, twice over with the rehearsal. The last
one answers for all of them: it runs before that migration commits, so a broken row leaves it pending, no server
starts, and a start killed at any moment checks again. The first keeps a database whose rows were broken before the
upgrade as it was, for the release it came from. Between them a broken row is found later than it was, with the
migrations before the last already committed. Only a start that nothing rehearsed can get there (a new container image, a
binary put in place by hand), and its way back is what it was: the snapshot the message names. A rehearsal that finds
one runs a second copy with a check after each migration, to name the one that broke it. Rows a later migration deletes
or drops with their table are no longer seen; `make upgrade-check` still checks after each migration, before a release.
