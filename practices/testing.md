# Testing practices (Nexul)

The testing standard for every language in the repository. Language-specific
mechanics live beside the code they test: `practices/go.md` section 10 for Go,
the Testing (frontend) section of `practices/react-guide.md` for the web app,
and the testing sections of `practices/native.md`, `practices/typescript.md`
and `practices/mcp.md`.

---

## 1. The coverage number is a floor, not a goal

CI enforces 80% line coverage as a hard gate and treats 90% as the team
target. Coverage is a minimum hygiene check, not a quality metric. A
codebase with 95% coverage and no error-path tests is worse than one with
70% coverage and every error path exercised.

### What the gate actually enforces

- 80% line coverage across the measured scope (see exemptions below).
- Branch coverage on the resilience middleware (retry, dedupe, dead-letter
  routing). These are the paths that break in production.
- Error-path tests for every use-case that returns an error. If a function
  has `if err != nil`, a test hits that branch.

### What the gate exempts

- Go coverage drops paths containing `/cmd/`, `/testutil/`, `/sqlcgen/`,
  `/t3rpctest/`, `/harnesstest/` and `/outboundtest/` (the fakes several packages' tests share).
- Pure wire types (structs with no methods, no validation) never appear in
  the coverage profile at all, since `go test` only emits statements for
  executable code.
- Frontend: `components/ui/` (shadcn primitives, tested by their own
  suite), `lib/utils.ts`, test setup and config files, and `main.tsx`, as
  listed in `web/vitest.config.ts`.

### Why not 100%

Chasing 100% teaches the wrong habit. Engineers end up testing getters, DTO
serializers, and `switch` default branches that can never fire. That time
is better spent on property-based tests, integration tests, or reviewing
the error paths that actually matter.

---

## 2. The test pyramid (our shape)

```
        /  E2E  \
       / Integration \
      /  Unit tests  \
     /________________\
```

- Unit tests (70% of effort): one function or method in isolation, fast
  (under 1ms each) and table-driven. Mock the repo interface, assert the
  use-case logic.
- Integration tests (25% of effort): a domain end to end with a real SQLite
  database (in-memory or temp file), real WebSocket, real HTTP; no mocks for
  the database. Verify that the outbox relay publishes, that the dedupe
  middleware skips duplicates, and that the dead-letter table gets written.
- E2E tests (5% of effort): manual, plus a few automated critical paths
  (create a ticket, deploy it, verify the topology update) against a real
  server and runner in Docker. These are slow and brittle; keep them few and
  high-value.

---

## 3. What to test (priority order)

1. Error paths. Every `if err != nil` branch. Every `ErrFatal` and
   `ErrRetryable` path. Every validation failure.
2. State transitions. Ticket open, in-progress, done. Deploy pending,
   running, healthy or failed. Test the valid transitions and the invalid
   ones.
3. Idempotency. Process the same event twice; assert no duplicate side
   effects.
4. Boundary conditions. Empty strings, zero values, max-length inputs,
   concurrent access (for the write serializer).
5. Happy paths. Test them too, but they are the last priority because they
   are the paths least likely to break silently.

---

## 4. What not to test

- Framework behavior. Do not test that React renders a `div`, or that
  `http.ServeMux` routes correctly.
- Third-party library internals. Do not test that `slog` formats JSON
  correctly.
- Trivial getters and setters with no logic.
- UI snapshot tests for layout. They break on every CSS change and teach
  nothing.

---

## 5. Test naming

```
Test<Function>_<Scenario>_<Expected>
```

Examples:
- `TestCreateTicket_WithEmptyTitle_ReturnsValidationError`
- `TestProcessDeployEvent_DuplicateEvent_IsSkipped`
- `TestRetryMiddleware_ExhaustedRetries_SendsToDeadLetter`

For table-driven tests, the `name` field in the test case is the scenario.

---

## 6. Mocking

- Mock at the interface boundary. The use-case takes a `TicketStore`
  interface; the test provides a fake. Never mock a concrete type.
- Every test double in this repo is a hand-written fake: a `type fakeXxx
  struct` that implements the real interface, backed by a map or a slice
  behind a mutex. A fake exercises the same contract the real SQLite
  implementation does, so it catches interface drift the moment a method
  signature changes; a mock library adds a second DSL a reader has to learn
  on top of the interface itself.
- When a test needs a call-count expectation (called exactly twice with
  these arguments), add a counter field to the hand-written fake and assert
  on it. That stays inside the same fake instead of pulling in a mocking
  library for one assertion shape.

---

## 7. CI enforcement

### Go

`scripts/ci.sh` is the source of record for every CI job: the workflow calls it, and `make ci` runs
the same jobs for the paths you changed, each job's steps side by side. Its `coverage` (`make
coverage`) builds every test binary with `-race` and `-coverpkg`, except
`internal/platform/storage`, whose tests run without `-race`: it is the largest suite, and the
detector still doubles its time, while the `server/cmd` integration tests still drive the storage
code concurrently under `-race`. The engine itself (`modernc.org/sqlite/lib`, `libc` and `memory`)
is compiled without `-race` everywhere (`RACE` in the script): its data lies outside Go's memory,
where the detector looks at nothing. Our code and the SQLite driver keep it. It runs one process per
20 tests of a package (the SQLite engine's allocator is one process-wide lock), drops the exempt
paths (section 1), and fails below 80% counting each package by its own tests; it prints the number
counting every package's tests beside it (ADR 0318). A test process over 240 seconds fails the run.
The workflow runs the packages in six shares side by side (`CI_GO_SHARD=1/6 scripts/ci.sh
go_tests`), dealt out by the seconds listed in `WEIGHTS`, and `go_gate` applies the gate to all six
together. `golangci-lint`, `govulncheck`, `go vet`, `go build` and the sqlc checks run beside it.
`coverage.filtered.out` and `coverage.html` upload as the `go-coverage` CI artifact.

### Frontend

`web/vitest.config.ts` is the source of record for the coverage thresholds
(the same 80% gate, measured by Vitest's v8 provider) and the exempt-path
list. The web job runs typecheck, lint, and
test with coverage, then build; `client-core/` is linted, tested and counted
toward the gate there. The native job runs typecheck, lint and Jest. The sdk
and automations jobs each run their own typecheck step, then their test
script, `bun test` in both.
`web/coverage/lcov.info` uploads as the `web-coverage` CI artifact.

---

## 8. Test data

- Use builder functions, not raw struct literals:

```go
func newTestTicket(opts ...func(*Ticket)) *Ticket {
    t := &Ticket{ID: "test-1", Title: "Test", Status: TicketOpen}
    for _, opt := range opts {
        opt(t)
    }
    return t
}

func withTitle(title string) func(*Ticket) {
    return func(t *Ticket) { t.Title = title }
}
```

- Never share mutable state between tests. Each test creates its own data.
- Never write to a live or shared database from a test. Tests use a
  temporary SQLite file; data is copied in, never symlinked, and never
  written back out.
- A test that needs a migrated database takes a private copy from
  `internal/platform/storage/testutil/migrated`, which migrates once per test
  binary, or not at all when `make coverage` built the run's image
  (`NEXUL_TEST_MIGRATED_DB`); replaying every migration costs half a minute under `-race`.
  The copy is opened without fsync (`testutil.Unsynced`), which was most of what a database test
  took on a busy disk. A test of what a crash leaves on disk opens its own path, which stays synced.
- Use `t.Cleanup` for teardown, not `defer` (cleanup runs even after
  `t.Fatal`).
- A property test draws its inputs from `pgregory.net/rapid` (Go) or
  `fast-check` (TypeScript), never `math/rand` or a seeded loop, so a failure
  prints a shrunk case. Each runs 100 cases; `RAPID_CHECKS` and
  `FAST_CHECK_NUM_RUNS` raise that for a longer run.

---

## 9. Flaky tests

- A flaky test is a bug. Fix it or delete it. Do not `t.Skip` it or add
  retries to mask it.
- Common causes: time-dependent logic (use `testing/synctest` for goroutine
  code, or inject a clock), port conflicts (use `:0` for a random port),
  race conditions (run with `-race`).
- CI runs with `-race` on every PR, over every package but storage
  (section 7), and runs each test the PR adds or touches many times:
  `go-stress` repeats the touched Go test functions (`-race -count=8`;
  `server/cmd` `-count=5` without `-race`), `web-stress` the changed web and
  `client-core` test files (`--repeats 4`). `scripts/ci.sh stress` runs both.
- Async code is tested by draining, never by sleeping: wait on a channel, a
  receipt, a WaitGroup, or `testing/synctest`'s virtual clock. Wall-clock
  sleeps in Go tests only go down (`internal/platform/boundaries/testdata/sleeps.txt`).

---

## 10. Performance changes

- A performance fix ships with a guard test that fails when the fix is
  reverted: revert it locally, watch the test go red, restore it. Without the
  guard the next refactor undoes the win and nobody notices. The guard
  counts something deterministic (components rendered, requests sent,
  statements run, allocations, modules in an import graph, goroutines left
  running), never wall-clock time, which flakes on a shared CI runner.
  `pageChunks.test.tsx`, the request counts in `liveRequests.test.tsx` and
  the phone's `requestCounts.test.tsx`, the statement guards in
  `server/cmd/access_memo_test.go` and goleak are guards of this kind.
- Numbers come from a production or release build on realistic data, never
  from a dev build: the web app from `vite build` under CPU throttling, the
  phone from a release build, the server on a copy of the database scaled to
  a heavy user. Dev builds add double renders, dev-only checks and
  unminified bundles that hide a cost or invent one. Alternate base and head
  runs and report medians, each timing beside the deterministic count that
  explains it.

---

## 11. Deleting a test

A test that guards nothing still costs a read on every refactor and hides
the tests that do guard something. Cleaning the suite is ordinary work, held
to the same bar as writing it.

### What goes

A test goes when it matches section 4, or when it:

- asserts only what the compiler, `sqlc`, or a generated catalog or schema
  already guarantees;
- restates the implementation: the expected value is computed by the code
  under test, a fake implements the behavior being asserted, or the
  assertion is the call order the code happens to use;
- cannot fail: no assertion, or only "does not panic" or "does not throw";
- duplicates another test of the same branch, such as table rows that take
  the same path, or a helper test beside a test of the real entry point;
- waits on time instead of a signal (section 9). `time.Sleep` inside a
  `testing/synctest` bubble is virtual time and does not count;
- exists only to keep a test-only export or wrapper alive. The export goes
  with it.

Slow is never a reason. A test that fails on the current code is a possible
bug: reproduce it before deciding anything.

### What stays without the owner's sign-off

These are scored like any other test, but never deleted without the owner
agreeing in the pull request:

- every guard in the table under "What enforces the rules" at the end of this file;
- `internal/auth`, `internal/platform/permissions`, and the audit
  classification in `server/cmd/audit_integration_test.go`;
- `internal/platform/storage` and its migrations;
- `internal/eventcatalog`, `internal/platform/live`, and
  `internal/platform/eventbus` (outbox, dedupe, dead-letter);
- `server/cmd/access_memo_test.go`, `server/cmd/list_paging_test.go`, and
  `server/cmd/json_parity_test.go`;
- every `main_test.go` that runs goleak, and the count guards in section 10;
- the simulation's rules and its regression sequences in `server/cmd/sim_*_test.go`.

### How

- One package or app per pull request, edited by test name: delete the
  function or the table rows, and keep the file while it still holds a kept
  test. Helpers and fixtures used only by the deleted tests go in the same
  pull request.
- The coverage gate still passes. A dip below 80% is filled with an
  error-path test, never by restoring a deleted one.
- The pull request body carries the before and after test count and
  uncached wall time (`go test -count=1 -json`, or the runner's summary
  line) from the same machine, and the rule each deletion matched.
- End-to-end specs stay few: the pull request that keeps a spec in
  `web/e2e/specs/` gives the critical path it guards in one line. A deleted
  unit test is never replaced by an end-to-end one.

## What enforces the rules

A rule a linter can check is checked by a linter, because prose rules get
skipped and lint errors do not.

| Rule | Gate |
|---|---|
| Early return after a return, no `else if` chains, no `fmt.Print` outside `cmd/` (Go) | `revive` (`indent-error-flow`, `superfluous-else`, `early-return`), `gocritic` (`ifElseChain`, `elseif`) and `forbidigo` in `.golangci.yml`; an `else` after a branch that does not return is not caught, so review it |
| No `else` and no `console.log` in TypeScript | `no-restricted-syntax` (`IfStatement[alternate]`) and `no-console` (`warn` and `error` allowed; tests exempt) in `web/eslint.config.js` (covers `client-core/`) and `native/eslint.config.js` |
| Go static analysis, formatting, imports, complexity | `golangci-lint` with `.golangci.yml`, in CI and `make lint` |
| Known-vulnerable Go dependencies | `govulncheck`, in CI and `make vuln` |
| Go coverage floor | `make coverage`, in CI and locally |
| Generated SQL code matches the queries | `sqlc vet` and `sqlc diff`, in CI and `make sqlc-check` |
| Web lint, types, tests, coverage | `bun run lint`, `typecheck`, `test` in `web/`, in CI |
| Native lint, types, tests | `bun run lint`, `typecheck`, `test` in `native/`, in CI |
| SDK and automations host types and tests | `bun run typecheck` and `bun run test` in each package, in CI |
| Desktop types, tests, build | the desktop CI job |
| Every pushed topic has an audience rule, and the topics the server pushes match the ones the web followers follow | `make live-topics`, `TestLiveRules_BridgedTopicsArePublished`, `TestLiveTopicsFile_MatchesTheRules` and `web/src/hooks/liveTopics.test.tsx` |
| The clients' typed permission list matches the server's catalog | `make permission-catalog` and `TestPermissionActionsFile_MatchesTheCatalog` in `internal/platform/permissions` |
| Every writing route names the permission it checks, and every web and phone write declares one the route accepts | `make permission-catalog`, `TestRoutePermissions_NameEveryWritingRouteAndOnlyCatalogActions` and `TestRoutePermissionsFile_MatchesTheRoutes` in `server/cmd`, and `client-core/routePermissions.test.ts` |
| Event schemas match the payload types and the published contract only grows | `make event-schemas`, `TestSchemas_MatchThePublishedContract` in `internal/eventcatalog/contract_test.go` |
| HTTP bodies through `jsonx` match the encoder it replaced | `server/cmd/json_parity_test.go` |
| An event payload's empty list is `[]`, never `null` | the contract test above, and `TestInsertOutboxRow_WritesAnEmptyListAsAnArray` |
| A memoised access check answers what an unmemoised one does, and a commit clears it | `TestIntegration_PermissionSuitesAnswerTheSameWithAMemoPerCall`, `TestIntegration_PermissionSuitesAnswerTheSameWithOneMemo` and `TestIntegration_LiveAudienceMemo_FollowsEveryChange` in `server/cmd/access_memo_test.go` |
| A list path's access reads stay the same at any length | the `TestStatements_*` guards in `server/cmd/access_memo_test.go` |
| No GET route or read-only tool runs more statements or reads more rows as every table grows, beyond what is listed with why | `TestReads_CostTheSameWhateverTheInstanceHolds` over `server/cmd/testdata/read_cost.txt` |
| Every table says how its growth ends, and the server's sweeps empty the ones listed as swept; no size a caller sends reaches the database unclamped | `TestTables_EachSaysHowItsGrowthEnds` over `server/cmd/testdata/table_growth.txt`, and `TestReads_AHugeLimitReachesNoStatement` |
| A joiner's collab replay rebuilds every increment, and a snapshot leaves no row it covers, in any order of updates, snapshots and resets | `TestCollabRepo_AReplayRebuildsEveryIncrementWhateverTheOrderOfCommits` in `internal/platform/storage/collab_model_test.go` |
| A background loop wakes on a write to every table its pass reads, and on no other | `TestLoopWrites_CoverEveryTableTheLoopsPassReads` and `TestStore_CommitsTo_AMachineTouchWakesNoLoopButTheMemo` in `internal/platform/storage` |
| A paged list tool shows each viewer what the row-by-row check showed, and reads about one page of rows | `TestListTools_ShowWhatTheRowByRowCheckShowed` and the `TestRows_*` guards in `server/cmd/list_paging_test.go` |
| Every non-GET route writes an audit row unless it is listed as read-only | `TestAudited_EveryRouteOfTheRouter_IsClassifiedByMethod` in `server/cmd/audit_integration_test.go` |
| A tool whose result has a field named like a token, secret, link or code is marked `MintsCredential`, so a sign-in grant cannot call it | `TestToolResults_CredentialsComeOnlyFromToolsMarkedMintsCredential` in `internal/mcp/credential_guard_test.go` |
| No goroutine outlives a package's tests | `goleak.VerifyTestMain` in each goroutine-owning package's `main_test.go` |
| The web shell loads no page, editor, canvas, voice or shader | `web/src/pageChunks.test.tsx` |
| A gated page's chunk loads only for a viewer who may open it | the gated page chunks cases in `web/src/RouterPermissions.test.tsx` |
| Every writing route names the live frame it sends, says why none is needed, or is a counted gap that no new route may add | `TestLiveWrites_EveryWritingRouteNamesAFrameOrSaysWhyNot` over `server/cmd/testdata/live_writes.txt`, and `make live-writes` |
| No ticket comes to wait on itself, and the board and a ticket's page agree on what is blocked, after any links, merges and un-merges | `internal/platform/storage/blockers_property_test.go` |
| A read tool shows an agent what the browser's routes show its person: opened or refused alike, the same things with the same values | `server/cmd/reads_property_test.go` |
| A save, a webhook, a run report or a notice handled twice leaves no row the first time did not, and a refused one leaves none | `server/cmd/handled_twice_property_test.go` |
| An open board, ticket and thread end like a fresh read, whatever order live frames, answers and the viewer's own moves arrive in | `web/src/hooks/liveFrames.property.test.tsx`, `native/src/hooks/liveFrames.test.tsx` (one server for both: `client-core/testing/liveWorld.ts`) |
| Requests one live frame or one phone session sends | `web/src/hooks/liveRequests.test.tsx`, `native/src/hooks/requestCounts.test.tsx` |
| `client-core/` lint, tests and coverage | the web job: `bun run lint` covers the folder, and vitest runs its tests and counts its code toward the 80% gate; each app's typecheck compiles what it imports |
| A phone query cached until pushed names a topic, and its topics and payload fields exist in the catalog | `bun run typecheck` in `native/`, through the `@ts-expect-error` cases in `native/src/lib/liveQuery.test.ts` |
| Writes on tickets, boards, merges, releases, claims, intake and asks that start at one moment end as they would one after another in some order | `server/cmd/overlap_property_test.go`; two saves of different parts of one project, lane, ticket type, saved view or series both stay: `overlap_saves_property_test.go` |
| A catalog topic reaches exactly the phone queries that declare it | the per-topic table test in `native/src/hooks/useLiveEvents.test.tsx` |
| Phone icons import by path; the SDK's event types import as types only | `no-restricted-imports` in `native/eslint.config.js` |
| A machine's or repository's name, a ticket's column, lane, type and thread, its finish date and a cycle's counts say what is so now, after any renames, moves, merges and unlinks | `internal/platform/storage/copies_property_test.go` |
| Web text sizes come from the type scale, no component writes its own focus ring, and no `Button` takes a `disabled:opacity-` class | `no-restricted-syntax` in `web/eslint.config.js` |
| Phone text sizes come from the type scale, and no `Button` takes an `opacity-` class | `no-restricted-syntax` in `native/eslint.config.js` |
| No arbitrary colour class (`bg-[#…]`, `text-[color-mix(…)]`) and no colour literal in a `style` or SVG colour prop, outside the listed palette files | `colourSyntax` and `paletteFiles` in `web/eslint.config.js`; `colourSyntax` in `native/eslint.config.js` |
| A web test asserts no class name (`toHaveClass`, `.className`, `classList.contains`) | `classAssertions` in `web/eslint.config.js` |
| No `setState` in an effect or during render, no ref read in render, in web and phone | `react-hooks` recommended (web spreads it; native gets it from `eslint-config-expo`) |
| Dependency freshness | Dependabot, weekly, grouped per directory |
| Every test database keeps the invariants (ADR 0325), fuzz targets find nothing past their seeds, and the guard packages' and `client-core/`'s tests kill their mutants | `.github/workflows/nightly.yml` nightly and by hand, each part a `scripts/ci.sh nightly` part: the Go suite with `NEXUL_INVARIANTS=1` and rapid at 1,000 checks, every `Fuzz*` target for 60 s, gremlins and Stryker scores with the lived mutants in the job summary (not gated yet) |
| Domains import no other domain beyond the listed edges | `TestDomains_ImportNoOtherDomainBeyondTheAllowedEdges` in `internal/platform/boundaries` |
| A list tool input named like a row field filters on that field | `TestListTools_AnInputNamedLikeARowFieldFiltersOnThatField` in `server/cmd/list_paging_test.go` |
| Every text column says what holds its length, and a value past the 500 characters of a name or the 2 MB of a text is refused | `server/cmd/text_limits_test.go` over `server/cmd/testdata/text_limits.txt` |
| No sequence of use-case calls by any kind of caller breaks a rule the model holds, and each sequence that once did stays fixed | `TestSimulation_FixedSeeds_BreakNoRule` and `TestSimulation_Regressions_StayFixed` in `server/cmd` (ADR 0305); `-sim.seeds`, `-sim.steps` and `-sim.procs` run a range of seeds for hours |
| A test a PR adds or touches passes many runs in a row | the `go-stress` and `web-stress` steps of `scripts/ci.sh` |
| Wall-clock `time.Sleep` calls in Go tests only go down | `TestSleeps_WallClockSleepsInTestsOnlyGoDown` in `internal/platform/boundaries` |
| No barrel re-exports in TypeScript | `no-restricted-syntax` (`ExportAllDeclaration`) in `web/eslint.config.js` and `native/eslint.config.js` |
