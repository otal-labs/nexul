package runner

// lastWithout0124 is the newest release without the runner additions of v0.3.124-beta: container_run (ADR 0361), a deploy's
// compose file (ADR 0370), stack_sleep (ADR 0420) and a build on another machine (ADR 0421). When a release is cut before
// one of them merges, that one needs this release's name instead.
const lastWithout0124 = "v0.3.123-beta"

// lastWithout0125 is the same for the runner additions of v0.3.125-beta: container_terminal and a container_run that asks its
// own commands switch (ADR 0480), database_dump (ADR 0505), the rules a run is held to (ADR 0510), a deploy's container_env
// (ADR 0520), a build without a Dockerfile (ADR 0540) and image_scan (ADR 0545).
const lastWithout0125 = "v0.3.124-beta"

// lastWithout0126 is the same for the runner addition of v0.3.126-beta: stack_stop (ADR 0593).
const lastWithout0126 = "v0.3.125-beta"

// lastWithout0129 is the same for the runner addition of v0.3.129-beta: the tokens of the runs going on a computer (ADR 0606).
const lastWithout0129 = "v0.3.128-beta"
