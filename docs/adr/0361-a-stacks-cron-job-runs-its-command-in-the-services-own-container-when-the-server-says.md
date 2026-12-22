# A stack's cron job runs its command in the service's own container, when the server says

Builds on ADR 0091, ADR 0206, ADR 0209 and ADR 0240.

"Run this nightly" had no home, so a team added a cron entry on the server by hand and nobody saw whether it ran.

Decision: a stack keeps jobs, each a cron expression, a timezone, one of the stack's services and a command. The server
keeps the schedule. When a job is due it asks the machine's runner to run the command inside the service's running
container, and stores how the run ended.

- **In the running container, by `docker exec`.** The command gets the image, the environment, the secrets the deploy
  resolved, the mounts and the networks the service has, and none of them pass through the server again. No container is
  started, so none can be taken for the stack's own or for a swap's `-next` or `-old` (ADR 0206), and removing the stack's
  containers ends whatever runs in them. A service that is not running cannot run its jobs, and the run says so. The image needs `sh`.
- **The server schedules.** One loop sleeps until the soonest due job, as checks do (ADR 0240), so a schedule is in one
  place and a run is seen as it starts. The price is that nothing runs while the server is down. A job whose runner is away,
  as every one is just after a restart, stays due and runs as the runner connects; 15 minutes after its time it is recorded as missed,
  once, however many times it passed.
- **Only where the stack runs.** A stack moved to another machine that has not deployed there still has its containers on the
  old one, so its jobs skip their times and say why until it has.
- **A new frame, never `shell_run`.** `container_run` goes to a machine's runner and answers with `shell_output` and
  `shell_result`. A runner that predates it would ignore a container named on a `shell_run` and run the command on the
  host, so an older one is refused by its version and the run fails saying the runner updates itself.
- **Killing it inside the container.** Killing `docker exec` leaves what it started running, so the command is started by
  a shell that first prints its process id, and a stop kills that process group from a second `docker exec`. A run is stopped
  after an hour, when its connection drops, when the runner stops, and when the stack is deleted. A runner that is killed
  outright cannot do so, and the command then goes on until it or its container ends.
- **One run at a time.** A job due while its last run is still going waits for its next time. Runs a restart cut off are
  ended as failed at the next start.
- **The rights of a deploy.** Adding or changing a job takes stacks:write, deploys:write and Deploy to on the machine: it
  runs a command with the stack's environment, which is what changing the stack's command and deploying it does. A token
  with any ask-first tool asks before `stack_update` with `job` (ADR 0236). Reading jobs and how runs ended takes
  stacks:read, their output stacks:logs.
- **Off, and bounded.** A job starts switched off and a stack keeps at most 20. A run keeps the last 200 lines, at most
  32 KiB, for a job's newest 100 runs; the run itself is dropped after 30 days. A deleted job's runs stay until then under its
  name; a deleted stack's go with it.
- **A command is treated as a secret.** People type passwords into commands. It is on the job alone, read by who may change
  the stack: never on a run, in an event, in an error or in a log line, and a job with no name is called after its service and schedule. Output and
  errors are masked twice, with the container's environment by the runner and the stack's by the server.
- **Two doors.** `GET`, `POST`, `PATCH` and `DELETE /api/stacks/{id}/jobs` and `GET /api/stacks/{id}/job-runs` serve the Jobs tab;
  `stack_get` returns `jobs` and, with `job_runs`, their runs, and `stack_update` takes `job` and `remove_job_id`. The text was paid for by
  shortening the stack tools' own. A run's output reaches an agent fenced as data, since a command prints whatever it read. `stack.jobs_changed`, `stack.job_succeeded` and `stack.job_failed` refresh the tab.

The cron parser moved from the plays domain to `internal/platform/cron`, which both schedules use.

Rejected: a one-off container per run, which needs the image, environment, mounts and networks rebuilt from a deploy that
may be weeks old, and a name and label that every teardown and swap must know; a schedule on the runner, which survives the
server being down but hides runs until it is back and needs jobs kept in step on every machine; and the host's shell,
which is Run commands on the machine (ADR 0209) and a wider right than a stack's.

Decided 2026-12-22.
