package runner

// lastWithout0124 is the newest release without the runner additions of v0.3.124-beta: container_run (ADR 0361), a deploy's
// compose file (ADR 0370), stack_sleep (ADR 0420) and a build on another machine (ADR 0421). When a release is cut before
// one of them merges, that one needs this release's name instead.
const lastWithout0124 = "v0.3.123-beta"
