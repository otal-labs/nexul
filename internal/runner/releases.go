package runner

// lastWithout0124 is the newest release without the runner additions of v0.3.124-beta: container_run (ADR 0361), a deploy's
// compose file (ADR 0370), stack_sleep (ADR 0420) and a build on another machine (ADR 0421). When a release is cut before
// one of them merges, that one needs this release's name instead.
const lastWithout0124 = "v0.3.123-beta"

// lastWithoutContainerShell is the newest release whose runner knows neither container_terminal nor a container_run that
// asks its own commands switch (ADR 0480). A release cut before those merge takes its place here.
const lastWithoutContainerShell = "v0.3.124-beta"

// lastWithout0125 is the same for v0.3.125-beta: a deploy's container_env (ADR 0520) and the rules a run is held to (ADR 0510).
const lastWithout0125 = "v0.3.124-beta"
