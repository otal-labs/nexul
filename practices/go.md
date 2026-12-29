# Go practices (Nexul)

The binding Go standard for this repository. Every Go
task starts here; read it before the first edit. Each rule carries the failure it
prevents, so it can be extended to cases this file does not list.

---

## 1. Project layout

```
cmd/nexul/main.go        # nexul: install, upgrade, status, uninstall
server/
  cmd/main.go            # nexul-server entry point
  Dockerfile.debug       # debug compose stack only; releases ship binaries
runner/
  cmd/main.go            # nexul-runner entry point
  Dockerfile.debug
internal/
  access/                # permission overwrite table: allow/deny per resource and user
  agent/                 # agent turn pipeline, T3 backend adapter
  attachments/           # attachment domain, bytes stored in SQLite
  auth/                  # sign-in, provider OAuth clients, sessions
  automations/           # automation dial-in and defaults
  botwebhook/            # bots: a conversation's webhook posters, their tokens and lifecycle
  chat/                  # chat domain: conversations, messages, unread state
  codereview/            # code review linking domain
  collab/                # collaborative editing session hub
  connectors/            # per-connector OAuth app config and credentials
  crashintake/           # crash reports a bot posts, turned into bug tickets and running notes
  deploy/                # deploy engine domain
  dns/                   # DNS adoption and exposure domain
  docs/                  # docs domain (use-cases, handlers)
  eventcatalog/          # aggregates every domain's published event topics
  githosts/              # the Gitea and Forgejo hosts a workspace connected, with their tokens
  gitprovider/           # git provider interface, its GitHub and its Gitea/Forgejo implementation
  harness/               # harness.Client interface, one implementation per agent harness kind
  install/               # the nexul command: services on systemd, launchd, Windows; a supervisor with no systemd
  integrations/          # external service integrations, scoped tokens
  issuesync/             # a repository's GitHub issues synced to its project's tickets
  livekit/               # minimal stdlib LiveKit client
  mcp/                   # MCP server adapter (tools/resources/prompts)
  memories/              # per-project agent memory domain, own entity from docs
  mentions/              # @-mention and chip resolution
  newservice/            # a service started from a template repository: the repository, its stack and its hostname
  pairing/               # device pairing exchange
  platform/              # cross-cutting infrastructure (shared by all services)
    backoff/             # the wait between a retry loop's attempts, doubling, with a random part
    eventbus/            # EventBus interface, in-process bus, outbox relay, dead letters
    storage/             # SQLite engine, migrations, repo interfaces
    logging/             # slog setup, ctx-logger, trace_id propagation
    config/              # env-based config loading
    jsonx/               # the one JSON encoder for what clients read (section 16)
    live/                # the live socket hub and its per-socket send queues
    opensocket/          # the one way a person's WebSocket opens, and what asks its check again
    repohost/            # the git host in a repository's owner, such as acme@git.example.com
    paging/              # the offset and limit window a list call takes
    permissions/         # the permission table every actor is checked against
    shelljob/            # a shell job's record, input checks and the queue a computer's and a machine's jobs share
    wake/                # the storage serializer's commit broadcast
    webhooksig/          # the X-Nexul-Signature HMAC every outbound webhook carries
  plays/                 # plays domain: user-fired Agent turn definitions and their runs
  presence/              # keeps a harness WebSocket open per paired computer
  push/                  # Expo push messages for each notification, per phone session
  repository/            # repo scanning for the project wizard
  roles/                 # role entity, permission catalog, protected Owner role
  runner/                # runner protocol domain (WS server side)
  templates/             # instance, workspace and project templates
  t3client/              # T3 Code harness client, orchestration protocol 1
  t3clientv2/            # T3 Code harness client, orchestration protocol 2
  t3rpc/                 # T3 Effect RPC transport over one WebSocket, shared by both protocols
  tenancy/               # workspace entity and membership
  tickets/               # tickets domain
  topology/              # topology model and canvas JSON schema
  voice/                 # voice channel domain
  workspace/             # projects, repositories, ticket moves, notifications inbox
ee/                      # enterprise features under ee/LICENSE.md: license/ (the key check), branding/ (name, logo, accent, imported theme), auditlog/ (audit retention and stream), instance/ (the instance_update tool), cmd/license-sign
web/                     # React frontend (see practices/react-guide.md)
native/                  # phone app (see practices/native.md)
client-core/             # modules the web and phone apps share (see practices/typescript.md)
sdk/                     # automation SDK (see practices/typescript.md)
automations/             # automation runtime host (see practices/typescript.md)
desktop/                 # Electron desktop shell (see practices/typescript.md)
```

### Seam rules (ADR 0017)

- `internal/platform/*` is imported by any domain or service.
- `internal/<domain>/*` is imported only by the service(s) that own it and by
  the MCP adapter. Domains do not import each other directly. They
  communicate via the `EventBus` interface.
- `server/cmd` and `runner/cmd` wire dependencies (composition root). They
  import domains and platform; domains never import cmd.
- `internal/<domain>/repo.go` declares the interface only; its implementation
  lives in `internal/platform/storage/`. Domains never import a concrete
  storage type. They depend on the interface (dependency inversion; the
  adapter stays in the outer layer).
- No circular imports. A circular import means the code needs a new platform
  package or an interface inversion.

---

## 2. Error handling

### Sentinel errors + wrapping

- The cross-cutting sentinels live in `internal/platform/errors`, imported as
  `apperrs` so callers can still import stdlib `errors`. Add one there, never
  a per-domain copy.
- Return sentinel errors from repos and use-cases; wrap with context at the
  boundary: `fmt.Errorf("get ticket %s: %w", id, err)`.
- Adapters are the only layer that translates them. `internal/platform/httpx`
  owns the status codes and the JSON error envelope every HTTP gateway
  returns; the MCP adapter in `internal/mcp/` turns them into tool error
  results (`practices/mcp.md`, section 8). A handler that
  writes its own status for a sentinel has put the mapping in two places.
- **Never** call `log.Fatal` or `os.Exit` outside `cmd/main.go`.
- A dropped error carries `//nolint:errcheck // <why losing it is fine>`;
  `make lint` (errcheck `check-blank`, nolintlint) refuses one without it.
- A read that failed is never told as a refusal: answer not found, unauthorized or forbidden only for the error that means
  it (`errors.Is`, `permissions.Refused`) and return any other. An unreadable database once signed everybody out.
  `boundaries/told_faults_test.go` lists the few functions that may answer any error with one class, each with why.

### Retryable vs Fatal (event handlers)

```go
var (
    ErrRetryable = errors.New("retryable")
    ErrFatal     = errors.New("fatal")
)

func Retryable(err error) error { return fmt.Errorf("%w: %w", ErrRetryable, err) }
func Fatal(err error) error     { return fmt.Errorf("%w: %w", ErrFatal, err) }
```

Handlers return `ErrRetryable` for transient failures (network blip, lock
contention) and `ErrFatal` for permanent ones (bad payload, schema mismatch).
The bus middleware checks `errors.Is` and routes accordingly.

---

## 3. Structured logging (slog)

- Use `log/slog` (the standard library, Go 1.21+). slog is the only logging
  API application code calls.
- Every request or message handler creates a child logger with `trace_id` and
  domain-specific fields via `slog.With(...)`.
- Pass the logger through `context.Context` using a typed key:

```go
type ctxKey struct{}

func FromCtx(ctx context.Context) *slog.Logger {
    if l, ok := ctx.Value(ctxKey{}).(*slog.Logger); ok {
        return l
    }
    return slog.Default()
}

func CtxWithLogger(ctx context.Context, l *slog.Logger) context.Context {
    return context.WithValue(ctx, ctxKey{}, l)
}
```

- `trace_id` is a UUIDv7 minted at the entry point (HTTP middleware, WS frame
  handler, MCP request handler) and carried in the context from there. It is
  time-sortable, so a log store can order records without a clock.
- Log at the right level: `Debug` for dev tracing, `Info` for lifecycle
  events, `Warn` for recoverable issues, `Error` for things that need
  attention.
- Never log secrets, tokens, or PII. Use redaction middleware if needed.
- The OpenTelemetry slog bridge is a sink beneath slog, never a second
  logger. `logging.NewWithOTLP` fans records out to the log store when one is
  configured and never blocks or fails the caller on it. ADR 0008 is why the
  bridge exists: the log store receives records over OTLP, so a handler
  underneath slog is how they reach it without giving application code a
  second logging API to call.
- stderr is always the primary sink. The browser posts its console errors to
  `POST /api/logs` and the server relays them under `source=web`. A machine's
  runner queues its records and sends them as `log` frames, and the automations
  host posts to `self/logs`; the server stamps the source, name, machine and
  version from the connection (`logging.Relay`) and writes to the log store
  alone, never trusting the payload. Nothing outside the server talks to the
  log store, and the server reads it back only through
  `internal/platform/logstore` (ADR 0155).

---

## 4. Configuration

- All config comes from environment variables, loaded once at startup in
  `cmd/`.
- Use a typed struct with `env` tags, or manual `os.Getenv` calls plus
  validation.
- No global mutable config. Pass config structs into constructors.
- Secrets (DB path, tokens) are env vars or mounted files. Never hardcode
  them and never commit them to source.
- Nothing is required at install time (ADR 0020). Every field either has a
  working default, is generated and persisted on first start, or is
  collected by the setup wizard into the database. Adding a required env
  var is a regression.
- Config structs implement `Validate() error`: required fields are checked
  for empty values, addresses parse as `host:port`, and invalid enum-like
  values (for example `LOG_LEVEL`) fail with a clear message instead of
  silently defaulting. Call `Validate()` in `cmd/` at startup and fail fast,
  because a bad config that starts anyway surfaces as a confusing runtime
  failure far from its cause instead of a clear one at boot.

---

## 5. Dependency injection

- Constructor injection. Every domain type has a `New(...)` that takes its
  dependencies as interface parameters.
- No global singletons. No `init()` side effects (except registering blank
  imports like `_ "modernc.org/sqlite"`).
- The composition root (`cmd/main.go`) wires everything. If wiring gets long,
  extract a `wire.go` or `bootstrap.go` in the same package. Do not
  introduce a DI framework.

---

## 6. Interfaces

- Define interfaces at the consumer side, not the provider side. The
  `EventBus` interface lives in `internal/platform/eventbus/` because that
  is where the consumers (domains) import it.
- Keep behavior interfaces small, three methods or fewer. Split an interface
  once it grows past that.
- Storage repos are exempt from the size rule. One `Repo` per domain
  aggregate is the pattern (`internal/tickets/repo.go`,
  `internal/docs/repo.go`). It carries every query its use-case needs. Past
  five methods, compose the repo by embedding small per-aggregate interfaces
  instead of one flat method list. Use-cases that need only a slice take the
  narrow interface.
- Accept interfaces, return structs.

---

## 7. Concurrency

- Channels transfer ownership. Mutexes protect state.
- Always pass `context.Context` as the first parameter to any function that
  does I/O, sleeps, or blocks.
- Every inbound handler (HTTP, WS, MCP) derives a `context.WithTimeout` (or
  `WithDeadline`) before doing work, and every outbound call (HTTP client,
  DB, bus publish) honors that deadline. No unbounded waits. A hung handler
  is a bug.
- Use `errgroup` for parallel work that needs cancellation; plain
  `sync.WaitGroup` covers the simple cases. If you introduce `errgroup`, add
  `golang.org/x/sync` to `go.mod`; it is not a direct dependency today.
- `sync.WaitGroup.Go` (Go 1.25) replaces the hand-rolled
  `wg.Add(1); go func() { defer wg.Done(); ... }()` pair for new code. One
  call starts the goroutine and registers it with the group, so the two
  steps can no longer drift out of sync.
- Never launch a goroutine without a clear shutdown path. Every `go func()`
  must be joinable, via `errgroup.Wait()`, a `done` channel, or context
  cancellation.
- Every test that needs a context calls `t.Context()` instead of building
  its own `context.Background()`. It cancels automatically once the test
  completes, before cleanup functions run, so a test can never outlive the
  cancellation it depends on.
- Tests of time-dependent goroutine code use `testing/synctest` instead of
  sleeping and polling for a result. `synctest` gives the test a virtual
  clock, so time advances deterministically instead of racing the real
  clock. This is the Go-native form of the rule to test async code by
  draining, not sleeping (`practices/testing.md`, section 9).
- `encoding/json/v2` stays out of this codebase while it is gated behind
  `GOEXPERIMENT=jsonv2`; its API is not final until it ships without the
  flag.
- A loop that delivers what a commit wrote (the outbox relay, the webhook
  relay, the audit stream relay, each automations dial-in connection) waits on the storage
  serializer's commit broadcast (`internal/platform/wake`). Between commits a
  relay sleeps with `wake.Sleep` until the earliest retry
  its queue holds, or a few seconds after a failed pass, so an idle relay
  reads nothing; `wake.Sleep` also ends by the wall clock, which a bare timer
  misses while the machine is suspended; a dial-in connection keeps a fallback ticker of minutes,
  which an idle automation holds open indefinitely. A fast ticker per loop
  costs a read on every tick while nothing happens, and still adds its
  interval to every delivery. Take `Next()` before reading, so a commit that
  lands during the read wakes the next wait instead of being lost.
- Every `time.NewTicker` is listed in `internal/platform/boundaries/tickers_test.go` with why it is
  not a poll, and every HTTP client built outside `netguard` in `outbound_test.go` with the one host
  it dials; a loop that reads while idle, or a URL a person or admin sets, is a ticket, not an entry.
- Each loop waits on `store.CommitsTo` with the writes that can give it work,
  listed in `internal/platform/storage/loop_writes.go`, so a heartbeat or a
  cursor write wakes no loop that never reads it. A loop that reads a new
  table adds it there; `TestLoopWrites_CoverEveryTableTheLoopsPassReads`
  fails until it does. A loop whose own writes no longer wake it reads again
  at once after a full batch, or a backlog waits out the fallback.
- A person's WebSocket opens through `opensocket.Accept` behind `RequireWS`,
  with the check it stays open under; the check runs again after a commit that
  could change its answer (ADR 0331). An upgrade anywhere else fails
  `boundaries/sockets_test.go`, because a socket nobody asks again outlives
  the access that opened it.
- A fan-out to many clients (the live hub, collab rooms) gives each client
  its own bounded send queue and writer goroutine. A full queue drops that
  client, which reconnects; it never blocks the publisher, because one
  client that stops reading would otherwise stall every other client for
  the write timeout. Dropping a client runs the full leave path and closes
  its socket, so a dropped peer can never keep acting on stale state. The
  writer stops when its connection ends.

---

## 8. Naming

- Packages: short, lowercase, no underscores (`eventbus`, not `event_bus`).
- Exported names: `CamelCase`. Unexported: `camelCase`.
- Interfaces: name by behavior (`Reader`, `TicketStore`), not by
  implementation (`SQLiteTicketStore`).
- Receiver names: a one or two letter abbreviation of the type (`s` for
  `*Server`, `r` for `*Router`). Keep it consistent within a file.
- Test helpers: `mustXxx` for functions that call `t.Fatal` on error.

---

## 9. Early return, no else

```go
func (s *Service) GetTicket(ctx context.Context, id string) (*Ticket, error) {
    ticket, err := s.repo.GetByID(ctx, id)
    if err != nil {
        return nil, fmt.Errorf("get ticket: %w", err)
    }
    return ticket, nil
}
```

No `else` after a return. No `else if` chains; use sequential `if`
statements with early returns. This keeps the happy path unindented and the
error paths at the top.

---

## 10. Testing (Go)

See `practices/testing.md` for the philosophy. These are the Go-specific
rules.

### Table-driven tests

```go
func TestParseDeployStatus(t *testing.T) {
    tests := []struct {
        name    string
        input   string
        want    DeployStatus
        wantErr bool
    }{
        {"valid healthy", "healthy", DeployStatusHealthy, false},
        {"valid running", "running", DeployStatusRunning, false},
        {"invalid", "bogus", "", true},
        {"empty", "", "", true},
    }
    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            got, err := ParseDeployStatus(tt.input)
            if tt.wantErr {
                require.Error(t, err)
                return
            }
            require.NoError(t, err)
            assert.Equal(t, tt.want, got)
        })
    }
}
```

### Testify

- Use `testify/require` for preconditions; it stops the test on failure.
- Use `testify/assert` for checks where seeing every failure in one run
  matters.
- Never call `t.Errorf` directly when `assert` or `require` gives a better
  message.

### Test file placement

- Unit tests: same package, `foo_test.go` next to `foo.go`.
- Integration tests: `integration_test.go` in the package, gated by the
  `//go:build integration` build tag or a `testing.Short()` check.
- Test helpers: a `testutil/` package, or exported helpers in `_test.go`
  files inside a `test` sub-package.

### Coverage

The 80% gate, its exemptions and the `-race` exception for storage are in
`practices/testing.md`, sections 1 and 7; `make coverage` is the command of
record. For a quick local look:
`go test -coverprofile=coverage.out ./... && go tool cover -func=coverage.out`.

### Static analysis

- `go vet ./...`, `golangci-lint` with the config in `.golangci.yml`, and
  `govulncheck` are the three hard gates. All three run in CI on the Go job
  and locally through `make lint` and `make vuln`.
- golangci-lint runs `errcheck`, `govet`, `staticcheck`, `ineffassign`, and
  `unused` as linters and `gocyclo` at complexity 15, plus `gofmt` and
  `goimports` (module path as the local prefix) as formatters.
- `scripts/ci.sh` step `go-deadcode` fails a function nothing reaches, and
  one only tests reach unless `scripts/deadcode-allow.txt` lists it with why.
- Fix all findings before opening a PR. No exclusions without a written
  rationale.

### Integration tests

- Use a real SQLite in-memory or temp-file database (not mocks) for repo
  tests.
- Use `t.Cleanup` to tear down.
- Use `t.Parallel()` where safe; in-memory SQLite per test is safe.

### Goroutine leaks

A package that starts goroutines (a hub, a relay, a protocol client, a
session) has a `main_test.go` with
`func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }`
(`go.uber.org/goleak`), so a goroutine still running after the package's
tests fail the run. `internal/platform/live`, `platform/shelljob`, `collab`, `runner`, `install`, `t3client`,
`t3clientv2`, `t3rpc`, `plays`, `agent` and `ee/auditlog` carry it. A leak found any other
way shows up in production as a goroutine count that only grows.

---

## 11. Imports

Group in three blocks, blank line between:

1. Standard library
2. Third-party
3. Internal (`github.com/otal-labs/nexul/internal/...`)

golangci-lint enforces this grouping through its goimports formatter,
configured with the module path as the local prefix. No dot imports. No
blank imports except for driver registration (`_ "modernc.org/sqlite"`).

---

## 12. Comments

- Exported symbols get a doc comment starting with the symbol name. One
  line.
- Everything else follows the hard rule 9 in `practices/README.md`. A TODO names its
  tracking issue: `// TODO(#42): ...`.

---

## 13. go.mod hygiene

- Minimal direct dependencies. Every `require` must earn its place.
- Before adding a dependency, check whether the standard library already
  covers it: `slices` and `maps` shipped in Go 1.21, the `net/http`
  method-and-wildcard router shipped in Go 1.22, and range-over-func
  iterators (`iter.Seq`) shipped in Go 1.23. The `go` directive in `go.mod`
  is the floor, and the `toolchain` line pins the exact release every build
  uses.
- Run `go mod tidy` before committing.
- Pin to semantic versions; avoid `+incompatible` unless unavoidable.
- Tools pinned for the repo, such as `sqlc` and `govulncheck`, are declared
  as `tool` directives in `go.mod` and run through `go tool <name>`, rather
  than `go run pkg@version` or a Makefile variable. A tool directive is
  checksummed in `go.sum` like any dependency, so the dependency bot tracks
  and bumps it the same way it tracks a library.

---

## 14. SQLite and SQL queries (sqlc)

### Connections and writes

- Every write goes through the storage serializer (`storage.Serializer`,
  `r.w.WithTx`), however small: a cursor or a read marker included. A write
  outside it races the serialized writers for SQLite's one write lock and
  waits out `busy_timeout` under contention, so the cheapest write becomes
  the slowest one. Never fire concurrent write transactions from several
  goroutines without it.
- Transactions begin `IMMEDIATE` (`_txlock=immediate`): a deferred
  transaction that reads before it writes fails at once with
  `database is locked` when another connection holds the write lock, and
  `busy_timeout` never gets the chance to wait.
- `storage.OpenDB` keeps a pool of 8 with `SetConnMaxLifetime(5min)` over
  WAL and `busy_timeout(5000)` pragmas. A single connection turns one stuck
  statement into an outage, and the lifetime cap recycles stale WAL
  snapshots. All 8 stay idle between requests (`SetMaxIdleConns(8)`):
  opening a connection re-parses the whole schema, so a lower idle cap
  makes every burst of parallel requests reopen connections. Do not raise
  the pool without a written rationale.
- A commit notifies the serializer's broadcast, which clears every access
  memo (section 17), and wakes each delivery loop whose tables it wrote
  (section 7); the serializer learns them from SQLite's pre-update hook. A
  rollback wakes nobody. A write that skips the serializer is also never seen
  by a memo, which goes on answering from what it read before.

### Schema, indexes and migrations

- Every index carries a comment naming the query it serves. The reason lives
  in the migration, where the next person changing the index will read it.
- An ordering index includes its tiebreaker column, for example
  `(ticket_id, created_at, id)`, so a pagination cursor stays index-only.
- List queries a client scrolls paginate by keyset. Offset pagination
  rescans every skipped row and drifts when rows are inserted mid-scroll.
  The one exception is a list whose public contract is an offset, every MCP
  list (ADR 0140): it reads `LIMIT` and `OFFSET` over an index that ends in
  the tiebreaker, so the skipped rows are index entries, and says in the
  tool's description when a new row shifts later pages.
- A list index on a soft-deleted table leads with the archive or delete
  column, so live queries scan only live rows.
- A shipped migration is never edited, renamed or deleted, and a new one is
  numbered above the highest: a database applies each once, by name.
  `migrations_ledger_test.go` checks both (`make migrations-ledger` lists a new
  one), and that a new one changing or dropping rows opens with `-- rewrites rows:`
  or `-- destructive:` and why.
- One migration in the merge queue at a time: two pull requests that each add
  one always conflict in `migrations.ledger`. Queue the second (`--auto` queues
  too) only once the first has merged: rebase, keep master's ledger, renumber
  your migration if its number is taken, and run `make migrations-ledger`. One
  already queued sits there as `UNMERGEABLE` and refuses pushes until you take it out:
  `gh api graphql -f query='mutation($id:ID!){dequeuePullRequest(input:{id:$id}){clientMutationId}}' -f id="$(gh pr view <n> --json id --jq .id)"`.
- Migrations are idempotent: `CREATE ... IF NOT EXISTS` everywhere, and a
  column add checks `PRAGMA table_info` first, because SQLite has no
  `ADD COLUMN IF NOT EXISTS`.
- An expensive computation that is stored is stored under a `UNIQUE` key, so
  recomputing it is an upsert and not a duplicate.

### Queries (sqlc)

Repos in `internal/platform/storage/` do not hand-write column lists,
placeholder rows, and argument lists that have to be kept in sync by eye.
Queries live in `internal/platform/storage/queries/<table>.sql`; `sqlc`
generates `internal/platform/storage/sqlcgen/` (committed, coverage-exempt)
from them against the migrations in `internal/platform/storage/migrations/`.
`deploys_repo.go` is the reference shape.

- Schema source is the migrations directory as-is. Adding a column is a new
  migration plus one edit in the `.sql` query, then `make sqlc`. CI runs
  `sqlc vet` and `sqlc diff` and fails when the generated code is stale.
- The domain repo interfaces (`internal/<domain>/repo.go`) are the contract.
  The `*Repo` structs stay as thin wrappers over `sqlcgen.Queries`: they map
  domain types to `Params` structs, convert rows back (`toDeploy`), wrap
  errors with context, and keep the `WithTx` and outbox pattern. Writes go
  through `r.q.WithTx(tx)` inside `r.w.WithTx`.
- Use `:one` for single-row reads, `:many` for lists, `:exec` for writes,
  and `:execrows` when the caller needs the affected-row count (a missing
  row returns `ErrNotFound`). `SELECT *` is fine; sqlc expands it at
  generation time.
- Nullable columns come out as `sql.NullString` and similar types. Convert
  at the wrapper; `nullString` wraps a required lookup key for a nullable
  column. Map `sql.ErrNoRows` with `notFoundIfNoRows`; constraint violations
  go through `classifyWriteErr`.
- Runtime `IN (...)` lists are `sqlc.slice('ids')`; keep the caller's
  empty-input early return. A parameter used more than once in a query is
  `sqlc.arg(name)` in every position it appears, because SQLite binds
  positional `?` placeholders in the order they appear, and a repeated bare
  `?` would double-count the value instead of reusing it. A parameter used
  once may stay a bare `?`; single-use `?` placeholders coexist with named
  `sqlc.arg` elsewhere in the same query, exactly as
  `internal/platform/storage/queries/access.sql`'s `CountOverwriteAllowAny`
  does, and it passes `sqlc vet`. Query names share one namespace across
  `queries/`, so prefix each with its entity.
- A bare aggregate (`SELECT MAX(x)`) is typed `any` because an empty set
  yields NULL; read it with `optionalInt`.
- Queries sqlc cannot express (table or column names chosen at runtime,
  optional `WHERE` clauses assembled in Go) stay hand-written next to the
  wrapper with a one-line `// hand-written: sqlc cannot express ...`
  comment. Do not contort the SQL to fit. A paged list with optional
  filters builds on `pageQuery` (`page_query.go`): it counts the matches,
  reads the window's ids, and the rows come back by id through sqlc, so the
  column mapping stays generated.
- A set an access check produced (projects, docs) binds as one JSON array
  read through `json_each`, rendered by `idsJSON`: one static statement
  serves any size of set, may name it twice, and an empty set matches
  nothing, where `sqlc.slice` rewrites the statement per length.
- Generated types use primitives (`string`, `int64`). Do not add sqlc type
  overrides pointing at domain packages; the wrapper is where the
  conversion belongs.

---

## 15. Library choices

These choices are settled. Reopen one only with a written reason.

- `modernc.org/sqlite` is the SQLite driver because it is pure Go, which the
  `CGO_ENABLED=0` static build requires.
- `coder/websocket` is the WebSocket library because it is the maintained
  successor of `nhooyr.io/websocket`, the same project under new
  maintainers rather than a fork.
- `google/uuid` generates every ID, including the UUIDv7 `trace_id` from
  section 3, because it already covers UUIDv7 generation correctly.
- `testify` is the assertion library across the test suite.
- `goldmark` renders markdown; it is the CommonMark-compliant standard
  choice for Go.
- `github.com/go-webauthn/webauthn` verifies passkeys (ADR 0177): attestation
  and assertion checks are cryptography the codebase must not write itself.
- `go.yaml.in/yaml/v3` is the YAML library, the maintained successor path
  now that the original `go-yaml` repository stopped taking changes.
- `github.com/modelcontextprotocol/go-sdk` serves the MCP protocol (ADR 0067)
  because it is the official SDK, held to full conformance with each
  specification revision. Only `internal/mcp/` imports it; domains declare
  tools through `internal/platform/mcptool`, whose input schemas come from
  the SDK's own schema library, `github.com/google/jsonschema-go`.
- OpenTelemetry appears only as the log exporter sitting beneath slog
  (section 3, ADR 0008), never as a second logging API.

No version numbers here; `go.mod` is the manifest of record.

---

## 16. JSON on the wire

- `internal/platform/jsonx` is the one encoder for everything a client
  reads: `httpx.WriteJSON`, MCP tool results and resources, live frames,
  and event payloads, which the outbox and the bus encode for webhooks and
  automations. It is `json.Marshal` with every nil slice written as `[]`, so a
  client never has to tell `null` from an empty list. A byte slice keeps
  `null`, and a nil slice under an `omitzero` field stays omitted.
- A domain returns its nil slices as they are, event payloads included. A
  hand-written "nil to `[]`" patch in a use-case or handler duplicates
  `jsonx` and drifts from it. The generated event schemas follow the same
  rule, so a list field there is an array, never `null`.
- `jsonx` never writes into the value it encodes, because handlers pass
  values other goroutines still hold; it copies only the path down to a nil
  slice and caches a plan per type. Keep both properties when changing it.
  `server/cmd/json_parity_test.go` encodes every domain's wire types with
  random values and fails when HTTP output changes.
- A type encoded in long lists has no `MarshalJSON` of its own.
  `encoding/json` re-scans a custom marshaler's output byte by byte, which
  more than doubles the time to encode a board's tickets. A wire shape that differs from the
  domain type is a plain wire struct the handler converts to, as
  `tickets.jsonList` does with `ticketJSON`.

---

## 17. Access checks in lists

Access answers are memoised (ADR 0135). The HTTP gateway gives each `/api/`
request a memo, the MCP adapter each JSON-RPC request, and the live hub's
audience one across frames; every commit clears them all. With a memo on the
context, a per-item `RequireProject` or `Can` in a loop reads each project's
layers once, so a list that checks rows by project needs no batching of its
own. Do not add a per-caller cache of access answers: it duplicates the memo
and, unlike it, misses the commit that revokes a grant.

A live frame is prepared once for everyone connected: its payload is decoded once, and the ticket or conversation it
names is read once and kept only for that frame. Each person's check then adds only their own access reads, so what a
frame costs does not grow with the people connected.

What the memo cannot share is a read per resource. A list of docs asks
`access.CanDocs` once for all of them, which reads their overwrites and where
they live in one statement each; pass the project when every doc is in it.
`permissions.Filter` still checks each distinct scope once, which is what
keeps a scope that needs its own read to resolve (a deploy's stack, a review's
repository) to one read per scope.

A list that pages filters by access in SQL (ADR 0140), never in Go after
reading every row. `access.CallerProjects` is the set of projects
`RequireProject` lets the caller through for an action, `ProjectsAnywhere`
the same for a named person with the workspaces they belong to, and
`DocsWith` adds the docs whose own overwrite turns their project's answer, and
`CallerStacks` the stacks whose rules turn it.
Only what no project set can express (a private channel's or a DM's members)
stays a per-row check, and it runs over every candidate before paging, so
`total` counts exactly what the pages hold. A list never stops at a scan
cap. `server/cmd/list_paging_test.go` holds each paged list tool to what the
row-by-row check showed every kind of viewer, and to about one page of rows
handed back; a new paged list joins both.

Background work (event consumers, play runs) carries no memo and reads every
time. A guard in `server/cmd/access_memo_test.go` pins each list path's
statements as the same at any length; a new list path joins it.
