# Runners update themselves: server-pushed, re-exec in place

ADR 0073 removed the container exception: every runner, the `instance` runner included, is a native service and updates this way.

A runner reports its version on every connect. When the server is a real release build and a connected runner
reports a different real version, the server sends it an `update` frame naming the version, a download URL back
to the server's own download route, and the release's sha256. The runner downloads the matching binary,
verifies the checksum, keeps the running binary as `<exe>.old`, renames the new one over it, and
re-execs itself in place (`syscall.Exec` on Unix; start-and-exit on Windows, which has no equivalent). A computer's
runner on Windows (ADR 0146) runs under its logon task's host, which sets `NEXUL_SUPERVISED`: there it only exits,
and the host starts the new binary, because a process it started itself would sit outside the host's job, where
ending the task could no longer stop it. A runner
mid-job defers the swap until nothing runs: no deploy, a cancelled one still stopping included, no teardown and no
command. It looks again after the download, just before the swap, because a reconnecting runner is sent the update and its
waiting deploys together. The update waits in the runner, not in the connection that brought it, until the swap has
worked: a dropped connection or a failed download leaves it for the next time work ends, and a verified download put off
that way is not fetched again. The bundled `instance` runner and any runner
running inside a container never apply this — they follow the compose image tag instead.

Rejected: refusing connections from an old runner and making the operator fix it by hand — that turns every
runner release into a support ticket, and the whole point of shipping a runner binary is that it runs
unattended on machines nobody wants to log into regularly. Also rejected: re-running the install command per
machine, driven from the server — that needs SSH access to every runner's host, which is exactly the credential
the runner model was built to avoid (the server holds no SSH keys and never connects into a target). Also
rejected: a separate updater process that supervises the runner and swaps its binary from outside — correct in
principle, but it doubles the thing to install and keep running per machine for a problem the runner can solve
for itself with a download and a rename.

A binary is at `<exe>` at every moment, and a swap or a re-exec that fails puts the old one back. Windows cannot replace a
running binary, so there it steps aside first.

The trade-off: a new binary that starts and immediately crashes (or, on Windows, a runner killed between the two renames)
is not self-healing — there is no supervisor watching it, beyond the service manager or the
Windows task host restarting the same broken binary. The checksum step catches a
corrupted download before anything is touched, but a binary that downloads intact, passes verification, and
still crashes on start has no automatic rollback; `<exe>.old` sits right next to it as the manual recovery.
Accepted because the failure mode is loud (the runner simply stops reconnecting) and the fix is a one-line
rename back, not a redeploy.
