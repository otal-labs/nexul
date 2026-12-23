# Architecture practices

The cross-cutting patterns every service and domain follows. Language-agnostic
where possible; the Go mechanics live in `practices/go.md` and the web client
in `practices/react-guide.md`.

## Principles

- A one-way door is a bug. Every way in needs a way out and a way to see it:
  archive needs restore, close needs reopen, and a soft delete names the rows
  it affects in its warning. Users do not read the code to learn what a
  button undid. `practices/README.md`, Hit every surface, checks this per feature.
- Build the smallest model that makes correct behavior unsurprising.
  Complexity is never preserved because it already exists, and machinery is
  never added because it looks impressive. Understand the real constraint
  first, then build the least that satisfies it.
- Complexity belongs at the adapter boundary. Domains stay pure, the UI stays
  dumb, and adapters (HTTP, MCP, the git provider, the runner protocol) do
  every translation. This is ADR 0017 and ADR 0019 stated as a habit.

## 1. Layered architecture per domain

A domain that owns entities, state transitions, and events lives in
`internal/<domain>/` with five files:

```
internal/<domain>/
  model.go          # domain types: structs, enums, value objects
  repo.go           # repository interface, implemented in internal/platform/storage/
  usecase.go        # the business rules; takes the repo and the bus as interfaces
  handler.go        # HTTP handlers, thin
  events.go         # the topics this domain publishes and the handlers for topics it consumes
```

A domain that exposes MCP tools adds `mcp.go` beside `handler.go`; both are
adapters over the same use-case (ADR 0019).

Why this shape:

- `model.go` is data plus validation and nothing else. It is the domain's
  vocabulary, so it imports nothing from the rest of the domain.
- `repo.go` declares the interface the domain needs. The implementation sits in
  `internal/platform/storage/`, so the domain never sees a concrete storage
  type and the storage engine can change under it.
- `usecase.go` is the only file that knows the rules. Handlers and MCP tools
  call it; nothing else does.
- `handler.go` and `mcp.go` parse input, call the use-case, and format output.
  A rule in a handler is a rule the other adapter does not have.
- `events.go` names every topic the domain publishes, with its payload type,
  in one `Topics()` function. That is what makes the event catalog
  enumerable and what its schemas are generated from.

Dependency direction:

```
handler, mcp -> usecase -> repo (interface)
                        -> eventbus (interface)
                        -> model
```

Handlers never import storage. Use-cases never import handlers. Models import
nothing.

A use-case that outgrows one file (about 1,000 lines) splits by capability
inside the same package: `usecase.go` keeps the `Service`, its constructor and
the shared helpers, and each capability gets its own file with its tests
beside it (`category_usecase.go`, `status_usecase.go` and
`notification_usecase.go` in `workspace`; `run_launch.go` and
`run_observer.go` in `plays`). A reader looking for how statuses work opens
one file. The split never makes a sub-package, which would need the
service's unexported state, and never splits by layer.

Which domains this covers, as the tree stands:

- Full five-file shape: `access`, `botwebhook`, `chat`, `codereview`, `deploy`, `dns`, `ee/license`,
  `docs`, `memories`, `pairing`, `plays`, `repository`, `roles`, `runner`,
  `templates`, `tenancy`, `tickets`, `toolservers`, `topology`, `workspace`.
- No `events.go` yet: `attachments`, `automations`, `connectors`,
  `integrations`. The file is added with the
  domain's first published event, never before, because an empty catalog entry
  is a contract nobody asked for.
- Thin variants: `mentions` has no `repo.go` (it reads through other
  domains); `auth` has no `usecase.go`;
  `gitprovider` and `voice` have no `repo.go` but do publish events; `crashintake` has only a model, a use-case and
  a handler, reading and writing through tickets and chat seams wired in the composition root. `issuesync` has no `mcp.go`: project_get and project_update carry it from `internal/mcp/composite`. Each
  follows the layers it has and grows into the full shape when it needs one.
- Protocol and infrastructure packages: `agent`, `collab`, `eventcatalog`,
  `harness`, `livekit`, `mcp`, `presence`, `push`, `t3client`, `t3clientv2`,
  `t3rpc`, `platform`. Shaped by their protocol, not by this template. They still obey the dependency
  direction. `harness` declares the one `harness.Client` interface the server
  talks to every agent harness through, with one implementation per kind
  (`t3client` is the first).

## 2. The EventBus is the microservice seam

The `EventBus` interface in `internal/platform/eventbus/bus.go` is the only
way domains talk to each other asynchronously (ADR 0013). Domains never import
each other; they publish and subscribe.

- Today every domain runs in one process and the bus is the in-process
  implementation in `internal/platform/eventbus/inprocess/`. Zero network
  hops.
- When a domain moves to its own service, the bus implementation changes to a
  message broker and the domain code does not change. That day has not come,
  and no broker adapter exists in the tree; ADR 0013 records the intended one.

Read the interface and the `Event` envelope in `bus.go`, not from a copy here.
The two halves mean different things:

- `Publish` and `Subscribe` are fan-out. At-most-once is acceptable; the
  outbox (section 3) upgrades critical paths to at-least-once.
- `Enqueue` and `Consume` are competing consumers: durable, at-least-once
  worker dispatch.

Topic names are `<domain>.<entity>.<action>`, for example
`deploy.service.healthy`, `ticket.created`, `runner.build.completed`.

Each domain declares its topics in its own `events.go` `Topics()` function,
each as an `eventbus.Topic` naming the payload type it carries, and
`internal/eventcatalog/catalog.go` aggregates them into the catalog of record.
A topic missing from `Topics()` is invisible downstream.

The catalog is additive only: a topic, once published, is a contract
(ADR 0044). Its schema is generated from the payload type (ADR 0137), so the
struct is the schema:

- A field's description is its `jsonschema` tag. A constraint the type cannot
  say is a tag beside it: `enum:"open,closed"`, `minimum:"1"`,
  `deprecated:"true"`, or `type:"object"` on a raw JSON field. A field without
  `omitempty` is required, because it is always sent. A list is an array,
  never `null`: the outbox and the bus encode payloads with `jsonx`.
- A payload type with its own `MarshalJSON` gets a `WireShape` method naming
  the type it encodes as; generation fails until it has one.
- A topic published with two payload types is declared once per type; its
  schema accepts either.
- `make event-schemas` rewrites `internal/eventcatalog/schemas.json`, the
  contract the SDK is generated from, and the compact copy the server
  publishes at boot. The contract test fails on a stale file and refuses a
  change that would break a consumer: a field removed or renamed, a type
  widened, an enum value dropped, a field no longer always sent. Add the new
  field beside the old one instead. A changed schema text becomes the topic's
  next version on the next boot.

## 3. Transactional outbox

Critical events (deploy status changes, ticket state transitions) go through
the outbox so a crash between commit and publish cannot lose them:

1. The use-case writes the domain change and an outbox row in the same SQLite
   transaction. Domains hand their repo `eventbus.OutboxEvent` values and
   import `internal/platform/eventbus`, never the `outbox` adapter package,
   because `outbox` imports `storage` and a domain importing it closes a cycle.
2. A background relay publishes each row under the row's own ID as the bus
   event ID (ADR 0018). That is what makes a redelivered row dedupeable. The
   storage serializer's commit broadcast wakes it after every commit that
   writes the outbox (`practices/go.md`, section 7), so a row goes out at
   once; a publish or delivery that failed is read again 5 seconds later, and an idle relay reads nothing. It
   starts last at boot, after every subscription, since a row relayed to a
   topic nobody listens to yet is marked published and lost.
3. The relay marks a row published only once every subscriber's chain has
   returned for it: handled, skipped as already seen, or dead-lettered. A
   crash, a shutdown or a failed dead-letter write before that leaves the row
   unpublished, and the relay sends it again; until then it skips a row it
   has handed out, and reads that many rows further, so a topic whose
   handlers are slow never holds back another's rows behind it.
   `docs/verification/outbox/` models this.
4. Consumers are idempotent: they check the processed-events store before
   acting.

The tables, as created in the first migration:

```sql
CREATE TABLE outbox (
    id          TEXT PRIMARY KEY,
    topic       TEXT NOT NULL,
    payload     BLOB NOT NULL,
    created_at  INTEGER NOT NULL,
    published   INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_outbox_unpublished ON outbox(published, created_at)
    WHERE published = 0;

CREATE TABLE processed_events (
    event_id    TEXT PRIMARY KEY,
    processed_at INTEGER NOT NULL
);
```

The bus never stores a bare `event_id`. Each subscriber wraps the store in a
scope that namespaces the key as `<consumer>:<event_id>`, so two subscribers
of one topic never see each other's records while a redelivery to the same
subscriber still dedupes. The consumer label is set explicitly in the
composition root and is stable across restarts; that is what lets outbox
redelivery dedupe survive a crash (ADR 0018).

## 4. Dead-letter queue

A message that exhausts its retries, or whose handler returns `ErrFatal`, is
written to `dead_letters` and acknowledged. The row is keyed by the event ID,
so a second failure of the same event updates it:

```sql
CREATE TABLE dead_letters (
    id          TEXT PRIMARY KEY,
    topic       TEXT NOT NULL,
    payload     BLOB NOT NULL,
    error       TEXT NOT NULL,
    attempts    INTEGER NOT NULL,
    created_at  INTEGER NOT NULL
);
```

The MCP server exposes `dead_letter_list` and `dead_letter_replay`, so an
agent can inspect and replay failures without a database shell. A replayed
event that came through the outbox goes back through it: one transaction
deletes the dead letter and marks the outbox row unpublished, and a replay
while that row is still being delivered is refused. Any other event is
deleted and published again on the bus.

## 5. Resilience middleware

Every subscription runs its handler inside the same chain, built in
`inprocess.Bus.addSubscriber`, innermost first:

1. Recover: a panic becomes an error instead of taking the process down.
2. Dedupe: the processed-events check under the subscriber's own scope. A
   seen event is acknowledged and skipped.
3. Retry: bounded exponential backoff with jitter (three attempts by default,
   100ms to 30s). `ErrFatal` skips the retries.
4. Dead-letter: on exhaustion or a fatal error, persist and acknowledge.

`Close` drains in-flight handlers under `DrainTimeout` (30s by default).

The chain is built per subscriber, not per bus, and that is deliberate
(ADR 0018): a chain shared across subscribers made the first subscriber to run
record the event ID and every other subscriber of the topic skip it silently.
`SubscribeWithConsumer` supplies the stable consumer identity the dedupe scope
is keyed on.

One component owns the retry policy for a path: this middleware for events,
the runner client for its connection. Everything below it tries once;
everything above it renders state. Scattered retry loops multiply each other
and hide which layer is failing. A transport failure and a domain failure are
handled differently: transport down means reconnect or replace the session,
while a domain error keeps the healthy connection and surfaces the error.

There is no throttle and no per-message timeout middleware. Handlers bound
their own work with the context deadline they derive (see `practices/go.md`,
concurrency), and back-pressure comes from the single SQLite writer.

## 6. Idempotency

Idempotency is a stored receipt, not a hope: the processed-events store is
the receipt that makes at-least-once delivery safe everywhere. Two layers, and
both are required:

1. The dedupe middleware skips an event ID the subscriber has already
   processed. The key is `<consumer>:<event_id>`, so a fanned-out event is
   processed once per subscriber and a redelivery to the same subscriber
   (outbox re-emit, dead-letter replay) is skipped.
2. The handler's own mutation is idempotent: an upsert, or "set state to X",
   never "increment". With SQLite's single writer the dedupe check and the
   mutation share one transaction, so they cannot race.

The first layer is an optimisation; the second is what makes at-least-once
delivery safe when the first misses.

## 7. Graceful shutdown

Every service:

1. Catches `SIGTERM` and `SIGINT`.
2. Cancels the root context.
3. Stops accepting new work: HTTP `Shutdown`, the WebSocket server stops
   accepting, the bus stops pulling.
4. Drains in-flight work under a deadline (30s by default).
5. Nacks unfinished messages so they redeliver on the next boot. Safe because
   handlers are idempotent (section 6).
6. Closes the database, flushes logs, exits 0.

## 8. The MCP server is one adapter of two

The MCP server in `internal/mcp/` and the HTTP gateway are two adapters over
the same use-case layer (ADR 0019). A tool calls use-cases; it never holds a
rule of its own. So:

- Every capability in the UI is reachable over MCP, and the reverse. A tool
  covers a task rather than one use-case (ADR 0068), so reachable means
  through some tool, not through a dedicated one.
- Operational internals (dead letters, run logs, topology mutation) are
  exposed to agents because they are just use-cases.

`practices/mcp.md` is the standard for everything MCP: transport, security,
the tool budget, naming, declaring tools, and the shape of results and errors.

## 9. The canvas JSON is the stored topology

The React Flow `nodes` and `edges` the browser serialises is the topology
the backend stores as a JSON blob and the MCP server mutates through tools.
There is no second hand-written topology type (ADR 0033). The stored JSON holds
nodes, edges, and positions only; the network boxes, gateway rows, and
hostname pills the canvas draws are derived at render time and never
persisted. The schema carries `schema_version` so it can migrate.

## 10. Git provider abstraction

`internal/gitprovider/provider.go` declares the interface; GitHub is the
implementation in `internal/gitprovider/github/`:

```go
type GitProvider interface {
    GetRepo(ctx context.Context, owner, name string) (*Repo, error)
    ListPRs(ctx context.Context, owner, name string, opts PROpts) ([]*PR, error)
    GetPR(ctx context.Context, owner, name string, number int) (*PR, error)
    PRsForCommit(ctx context.Context, owner, name, sha string) ([]*PR, error)
    MergedInto(ctx context.Context, owner, name string, number int, sha string) (bool, error)
    CreateWebhook(ctx context.Context, owner, name string, cfg WebhookConfig) (string, error)
    ListWebhooks(ctx context.Context, owner, name string) ([]Webhook, error)
    UpdateWebhook(ctx context.Context, owner, name, hookID string) error
    DeleteWebhook(ctx context.Context, owner, name, hookID string) error
    GetTree(ctx context.Context, owner, name, ref string) ([]TreeEntry, error)
    GetFile(ctx context.Context, owner, name, ref, path string) ([]byte, error)
    ListIssues(ctx context.Context, owner, name string, opts IssueOpts) ([]*Issue, int, error)
    GetIssue(ctx context.Context, owner, name string, number int) (*Issue, error)
    CreateIssue(ctx context.Context, owner, name string, in IssueInput) (*Issue, error)
    UpdateIssue(ctx context.Context, owner, name string, number int, patch IssuePatch) (*Issue, error)
    ListIssueComments(ctx context.Context, owner, name string, number int, since time.Time) ([]*IssueComment, error)
    CreateIssueComment(ctx context.Context, owner, name string, number int, body string) (*IssueComment, error)
    UpdateIssueComment(ctx context.Context, owner, name string, commentID int64, body string) (*IssueComment, error)
    DeleteIssueComment(ctx context.Context, owner, name string, commentID int64) error
}
```

Adding another host is a new package behind the same interface. Nothing
outside `gitprovider` imports the GitHub package.

## 11. Runner WebSocket protocol

The runner connects out to the server over one WebSocket (ADR 0031); the
server never dials the runner, so a runner behind NAT works. Frames are JSON
with a `type` discriminator, declared in `internal/runner/protocol.go`:

- Server to runner: `assign_build`, `assign_deploy`, `cancel`,
  `logs_request`, `logs_cancel`, `harness_dial`, to a personal runner
  `git_clone`, a clone with a token for the one repository (ADR 0167), and `restart`, which it answers before it re-execs itself (ADR 0052), `install_tool`, which installs git or gh with the command its facts reported, and `git_identity`; to either `shell_run` and `shell_cancel`, a command run in its shell, which a machine runner takes only once its operator installed it with `--allow-shell` (ADR 0209), and `terminal_open`, a terminal under the same opt-in, answered with a stream of its own or `harness_dial_refused` (ADR 0212); and to a machine runner
  `join_networks`, `gateway_routes`, which rewrites a running proxy
  gateway's exposure routes (ADR 0157), `stack_teardown`, which removes a
  deleted managed stack's containers (ADR 0158), and `metrics_wanted`, which
  starts its once-a-minute `machine_metrics` (ADR 0221), with each container's CPU and memory when it sets
  `stats_wanted` (ADR 0244), and `image_scan`, which scans the images of a stack's containers and is answered by
  `image_scan_result`, with `image_scan_clear` to remove the scanner (ADR 0545).
- Runner to server: `heartbeat`, `build_progress`, `build_result`,
  `deploy_log`, `deploy_progress`, `deploy_result`, `logs_chunk`, `logs_end`,
  `harness_dial_refused`, `git_clone_result` (naming a missing tool), `restart_result`, `install_tool_result`, `git_identity_result`, `shell_output` and `shell_result`, `join_networks_result`, `gateway_routes_result`, `stack_teardown_result`, and from a machine runner `container_event` and
  `container_states`, Docker's die, oom, start, kill and stop events and a
  snapshot taken whenever its event stream (re)starts, `request_counts`, the
  requests each proxy router served since its previous 30-second read, `machine_metrics`, its host's disk and memory
  once a minute after the server asked, and `log`, a
  machine runner's own records for the server to relay.

A personal runner answers `harness_dial {id}` by opening a WebSocket of its
own to `/api/runners/streams/{id}` and copying bytes between it and T3 Code
on loopback (ADR 0146). The harness's bytes never ride the control
connection, so a stream cannot delay a heartbeat or another stream.
It answers `terminal_open {id, cols, rows}` the same way, but the stream
carries messages rather than bytes: binary ones are the terminal's bytes
both ways, a text one towards the runner is a new size and one from it
the shell's exit (ADR 0212). `database_dump` saves, loads, moves or removes a dump of a stack's database, answered by
`database_dump_result` or, for one that moves a file, on a stream (ADR 0505).

The server-side handler translates runner frames into bus events. It is a
producer on the bus, not the bus. A frame type the handler does not know is
logged and skipped, never a reason to close the connection: a runner newer than
its server must stay connected. A new runner-to-server frame is sent only once
the server has asked for it, so an older server never receives it at all.

## 12. Single-tenant per install

One installation holds one owner's data (see `CONTEXT.md`, Instance). No
tenant IDs in queries,
no row-level security, no cross-tenant leakage to reason about. Anyone who
needs isolation runs a second instance.

## 13. Integrations are external services

Third-party integrations extend the product without running inside it
(ADR 0043):

- An integration is its own service. The server never loads third-party code,
  so an integration only knows what its scoped token allows.
- Outbound webhooks are one more subscriber: the catalog fans out to registered
  URLs as HMAC-signed POSTs through the outbox, retry, and dead-letter path.
  No new machinery.
- Integrations call the same HTTP gateway the browser uses, authenticating
  with a scoped, revocable API token instead of a session (ADR 0019). Not a
  third adapter.
- The contracts are the product: the versioned event schemas (ADR 0044) and
  the generated OpenAPI document (ADR 0045). The SDK derives from them, which
  is what lets an integration be written in any language.
- The HTTP gateway only grows (ADR 0082): a route or field a released client
  may call is never removed or renamed; a replacement ships beside it. The
  public `GET /api/about` is how a client checks the server is new enough.
- Trust is tiered. Registry entries are `verified` or `community`. Least
  privilege scopes, signed webhooks, revocable tokens, and an audit log are
  the baseline.
- The audit log records changes, not reads, from both adapters, and keeps
  them 45 days, or as long as the enterprise setting says (ADR 0138,
  ADR 0190). A GET writes no row; a non-GET route that only
  reads joins the list in `integrations.Audited`, which a test checks
  against the real route table. An MCP tool that is not read-only writes
  one row per call through the adapter's audit hook.
