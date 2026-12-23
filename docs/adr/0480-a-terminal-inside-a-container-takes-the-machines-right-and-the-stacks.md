# A terminal inside a container takes the machine's right and the stack's

Builds on ADR 0209, ADR 0212 and ADR 0361.

When a deploy came up but misbehaved, looking inside its container meant SSH to the machine and `docker exec` by hand,
past Nexul's permissions and its record.

Decision: a stack's container is one more place a machine's terminal opens in, and one more place `command_run` runs in.

- **The machine's right, and the stack.** It takes Run commands (`machines:shell`) on the machine the stack runs on, both
  switches a machine's terminal needs (the runner's own opt-in and the machine's in Nexul), and being able to open the
  stack. The rights of a deploy or a cron job are not enough, though a cron job runs a command in the same container: a
  job is a stored line others can read, a shell is whatever its person types next. No role gains anything.
- **Held while it is open.** Losing Run commands, the switch going off, no longer being able to open the stack, and the
  stack being deleted each end the terminal or the command.
- **The container comes from Nexul's record.** A caller names a stack and one of its services. A service scaled to
  several containers has one on record, the one its logs come from. A stack moved to another machine and not
  deployed there is refused, since its containers are on the old one; one moved before its first deploy keeps the machine
  its import found them on. The runner then checks that the container is the stack's: by Nexul's own label where there is
  one, else by its compose project or its name, since an imported gateway goes by its name and an image can bring a
  project's label along. Both hold for a stack's jobs too, so an import refuses containers grouped under a name that is not
  their project's.
- **A frame of its own.** `container_terminal` opens it on the stream a terminal has. A runner that predates it would skip
  the container on a `terminal_open` and open its machine's shell, so an older one is refused by its version. A command goes as
  `container_run`, marked so that the runner's own switch applies, which a stack's jobs do not ask.
- **Everything it started ends with it.** Killing `docker exec` leaves the shell running, and an interactive shell gives
  each job a process group of its own. So the shell prints its process id before it starts, which the runner keeps from the
  viewer, and at the end a second `docker exec` kills every process in its session and every one that inherited the
  terminal's mark in its environment, so a program started in the background or as a daemon goes too. Container id and start
  time must still match: after a swap the name is another container's, and after a restart the process ids are.
- **An image is a stranger's.** What it prints before the process id is bounded in size and time, and whatever it started is
  ended. The shell and the clean-up are found by path (`/bin/sh`, else `/busybox/sh`) and the clean-up runs on a fixed `PATH`:
  its last pass is root's, and the app may be able to write to a folder on the image's.
- **An update waits for it,** as it does for a command, since a process that is replaced cannot clean up. A runner that is
  killed outright cannot either; a `bash` it left at its prompt then ends itself after 35 minutes, anything else with the container.
- **30 minutes without typing closes it, and 12 hours whatever is typed,** so one terminal can't hold an update back for ever.
  What the shell prints does not count. A machine's or a computer's terminal keeps having no such limits.
- **Ctrl+P is the shell's.** Docker can't be told to have no way out of a terminal, so it gets Ctrl+^ Ctrl+@ twice, and a
  lone Ctrl+^ arrives with the next key.
- **The machine's record.** A row in `runner_shell_jobs` with the stack, its name then and the container, read by whoever
  holds Run commands on the machine: they could read as much from the machine's own shell. Never what was typed, and what was printed without the values of the
  stack's environment, a command's for its viewers too, as in its logs. A value a secrets manager resolved at the deploy is not known to the server and stays.
- **`bash`, else `sh`, as the image's user, with its environment,** and no login shell, whose profile would replace the
  image's `PATH`. An image with neither is refused with that reason.

Rejected: a sidecar with tools for an image without a shell, which adds a container to someone's stack; the rights of a deploy;
and a read-only mode, which the Logs tab is.

Decided: 2026-12-22.
