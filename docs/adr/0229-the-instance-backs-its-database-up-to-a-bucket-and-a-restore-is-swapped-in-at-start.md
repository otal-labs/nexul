# The instance backs its database up to a bucket, and a restore is swapped in at start

Status: accepted.

The instance is one SQLite file, and the only copy Nexul made was the one before a migration, on the same disk. Now an
Owner names one S3-compatible bucket in Settings, Instance, Backups, and the database is copied there every night. It
is off until someone switches it on, since it sends the whole database outside the instance on a schedule.

**A backup is readable by whoever reads the bucket.** It is the whole database in the clear: every doc, ticket,
message, upload and account email. Sessions and tokens are hashed and sealed secrets need the auth secret, which is
not in it; everything else is there. The guide says so in those words.

**The copy.** `VACUUM INTO` writes one consistent view while writers go on. The copy is then opened read-only and must
pass `PRAGMA integrity_check` and hold a schema this server knows before it is uploaded; one that fails is never
uploaded. Its sha256 travels as object metadata, so an instance that never made the copy can still check a download.
Copies are not encrypted by Nexul in this version: the bucket's own encryption and an https endpoint are what protect
them, and http is taken only for storage on the same machine. A key the owner holds is a later version.

**The schedule.** 02:00 UTC, with no setting for the hour. The loop wakes on a timer, at least hourly, and starts a
backup when none has started since the last 02:00: a night a stopped server missed still runs, the first backup runs
within the hour of switching on, and one that failed or was interrupted waits for the next night, so a backup that
takes the server down cannot loop.

**The bucket is the record.** After a restore the database's own rows are older than the bucket, and a fresh instance
has none. So the rows are reconciled against a listing: a copy no row knows joins as found, a row whose copy is gone is
dropped. Retention is a count, applied after each uploaded backup, and deletes only backups this instance made: a
found copy is another instance's, or one written after the point of a restore, and is listed and restorable but never
deleted. Each instance stamps an id of its own, made with its first settings, into every object's name, so two
instances in one folder neither collide nor count each other's. A restored database carries its source's id and rows,
and the source may still be running (a restore drill on a second machine), so the swap itself gives it a new id and
marks every row found before any server opens it: a restored instance never overwrites or deletes anything from
before the restore. For the same reason the swap keeps every DNS change that was on trial in the copy (ADR 0299): past
its deadline there, the first pass would undo at the provider what someone has kept since. Queued mail and webhook
deliveries are left as they are and go out again.

**A new bucket never waits for a backup.** The rows are the saved bucket's, so a backup for another one must not write
them. Saving another bucket, folder or key ends the running backup as failed instead of refusing the save: the reason to
change them is often a wrong address the upload hangs on, or a key that leaked. A restore refuses the change, since it
is about to replace the settings too. A transfer of which nothing moves for five minutes ends.

**Restore is staged, then swapped in before the database is opened.** Replacing the file under a running server is
unsound, so a restore never does. The copy is downloaded, checked (integrity, schema, checksum) and placed beside the
database with a marker; only then does the server stop, and its service manager starts it again. Before opening the
database, the start checks the staged copy once more, moves the live database into `data/backups/` as
`before-restore-<time>.db`, and renames the copy into place. That name is outside the migration snapshots' on purpose:
the keep-five prune and the downgrade guard match `nexul-*.db`, and the start that restores an older copy also
migrates it, so under a snapshot's name the replaced database was the first file that prune deleted. Nothing deletes
it. A copy that fails a check is dropped and the server starts on the database it had. A staged copy lives one hour:
past that the start drops it and tells the Owners, so a restore asked for today never lands at an unrelated restart.
The swap records the set-aside name before it moves anything and can be resumed after a stop at any point, taking the
old database's write-ahead log with it so none is replayed onto the new one. A set-aside name is never used twice, so
no database set aside is written over. A second restore, and an upgrade's rollback, are refused while a swap is
half-done, because its marker is the only record of what is left to do; the next start finishes it. When the live
database can't be moved into `data/backups/` (the folder links to a disk that isn't there), the copy is dropped and the
server starts on the database it had. A start never opens an empty instance where a database was: with nothing at the
path and a `before-restore-*` or `failed-upgrade-*` file in the folder, it refuses and names the file.
`nexul server restore <file>` stages a file the same way.

**One process at a time.** Those rules hold for one start or one rollback, not for two at once: a start that has found
the database in place opens an empty one if a rollback moves it a moment later. So a server takes a lock beside the
database, `nexul.db.lock`, before it swaps anything and keeps it until it exits, and a rollback holds it while it runs.
Whoever comes second waits ten seconds, then stops and names the holder. That also keeps a second server, on another
port or in a second container, off the same database, which ADR 0013 assumes. The kernel drops the lock with the
process, so a crash or a power cut never blocks a start; the file itself stays and means nothing. Staging a restore
works beside a running server, so it takes a second lock, `nexul.db.restore-lock`, that a start holds only while it
swaps, and waits for as long as a backup is still being copied. On a file system without locks the server logs that and
runs.

**Root works as the server's user.** `nexul` runs `rollback`, `restore` and `rehearse` as root, in a folder that is the
server's own. There the server's user could leave a link where root is about to read or write, and be handed a file only
root may read. Checking each path loses to the next one added, so these commands give root up for the owner of the
folder before they touch it. That also leaves nothing behind the server cannot open. The one file opened as root first
is a backup named on the command line, and only when no part of its path leads through that folder.

**Confirmation and who.** A restore needs the backup's own name typed back, checked in the use-case, and a new
permission, `instance:restore`, which only an Owner holds until a role is given it: changing the settings does not
give the restore.

**Not over MCP.** `instance_get` shows the settings and the newest backups, and `instance_update` takes a `backups`
block that saves them and can start a backup. A restore is deliberately not a tool. ADR 0019 says every capability
reaches agents; this one is held back because the confirmation is the point, and an agent that supplies its own
confirmation has confirmed nothing. It also replaces the session the agent is acting under. An agent can do everything
up to it.

**The auth secret is not in a backup** (ADR 0183). A restore onto a new machine needs the old `auth-secret` file, or
the sealed values (connector and sign-in secrets, stack secrets, the bucket's own key) cannot be read and must be typed
again.

**Dependency.** `github.com/minio/minio-go/v7` is the S3 client: request signing, multipart uploads of a large
database, retries and the differences between S3-compatible stores are not code to write here.

The backups block raises `advertisedBudget` by 1,160 characters, to 211,700.

Events: `instance.backup_started`, `instance.backup_completed`, `instance.backup_failed`,
`instance.backup_settings_changed`, `instance.restore_changed`. A failed backup, and a restore applied or refused,
reach every Owner's inbox.

Later: stack volumes and database dumps, point-in-time restore from the WAL, encryption with an owner-held key, a
stale-backup alert, the hour as a setting.

Amended 2026-12-27: a `backups` block no longer saves the settings. It proposes them, and a person approves them on the
card (ADR 0607).

Decided: 2026-12-10. User guide: `website/src/content/docs/docs/guide/backups.md`.
