---
title: Scheduled jobs
description: Run a command on a schedule inside one of a stack's containers, and see how each run ended.
sidebar:
  order: 6
---

A job runs a command on a schedule inside one of a [stack](/docs/guide/stacks-and-deploys/)'s containers: clean up files, send a report, refresh a cache. To be told when a job elsewhere did not run, use a [heartbeat check](/docs/guide/stack-health/#did-the-nightly-job-run) instead.

## Add a job

Open the stack's **Jobs** tab and choose **Add job**:

- **Name**: optional. Without one a job shows its command to whoever may change it, and its service and schedule everywhere else, such as under **Runs**.
- **Service**: whose running container the command runs in, as that container's user and with its environment and files. The stack needs a deploy first, and the image needs `sh`.
- **Command**: anything `sh` runs, up to 4,000 characters. Only those who may change the stack can read it; still, keep passwords in the environment rather than typing them here.
- **Schedule** and **Timezone**: five cron fields (minute, hour, day, month, weekday), such as `0 2 * * *` for every day at 02:00, read in the timezone you give. The form says it back in words.

A job starts switched off: flip its switch to start it, and back to stop it. A stack keeps at most 20. Adding, changing or removing one takes `stacks:write` and `deploys:write` on the stack and **Deploy to** on its machine, because a job runs with the stack's environment.

## See how it went

**Runs** under the jobs lists every run of the last 30 days, newest first: whether it succeeded, its exit code, how long it took, and when. Open one for the last 200 lines it printed (at most 32 KB, kept for a job's newest 100 runs). Reading the output takes `stacks:logs`, and environment values of six characters or more show as dots.

A run fails when the command exits with anything but 0, and when it couldn't start: the service has no running container, its image has no `sh`, or the runner is too old and still has to update itself.

## When a run is late, stopped or missed

- A run is stopped after an hour, and when the runner stops or loses its connection. A deploy that replaces the service's container ends a run inside it too, so keep long jobs clear of deploys.
- A job due while its last run is still going waits for its next time.
- A job whose time passed while the server restarted or the machine's runner was away still runs, up to 15 minutes late; after that it is listed once as missed. While no runner on the machine is connected, the card says so.
- When clocks go back, a job for every hour (`*` in the hour field) runs in both showings of the repeated hour, and any other job only in the first. When clocks go forward, a time inside the skipped hour does not run that day.
- After you move a stack to another machine, its jobs wait, and the card says so, until it has deployed there. A [sleeping branch copy](/docs/guide/branch-deploys/#let-idle-copies-sleep) skips its times, and so does every job in an [archived workspace](/docs/guide/projects-and-repositories/#archive-a-workspace).
- Removing a job keeps its runs until they are 30 days old. Deleting the stack removes both and stops what is running.

Agents read `jobs` on `stack_get`, their runs with `job_runs` (and one run's output with its `run_id`), and add or change a job with `job` on `stack_update`, or remove one with `remove_job_id`. A run ending publishes `stack.job_succeeded` or `stack.job_failed`.
