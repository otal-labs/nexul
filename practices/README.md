# Practices

The coding standard for this repository, one file per language or surface.
The table below maps every task to the file it needs; a pull request is
reviewed against these files, not against whatever nearby code happens to
do. The coding standards page on the docs site is a digest of them.

| File | Read it when | What it holds |
|---|---|---|
| `architecture.md` | Touching any Go domain, the event bus, the MCP server, or a service boundary | The principles (one-way doors, the smallest model, complexity at the adapters), the per-domain layer shape, the EventBus seam, outbox, retries and idempotency, shutdown, the adapters |
| `go.md` | Writing Go | Layout, errors, logging, config, injection, concurrency and delivery loops, tests and goleak, SQLite and sqlc, JSON on the wire, the access memo and access checks in lists |
| `mcp.md` | Touching the MCP adapter, the tool contract, or any domain's `mcp.go` | Transport and security, the tool budget, naming, declaring tools, result and error shape, instructions, resources and prompts, testing |
| `react-guide.md` | Writing anything in `web/` | The Frontend Commandments, structure, data fetching and the ticket cache, state, forms, the API layer, live followers and the live topic contract, the canvas, styling mechanics, testing, performance |
| `native.md` | Writing anything in `native/` | The phone stack, which web rules carry over and how, navigation, styling, query declarations and the socket, testing, running and releasing |
| `typescript.md` | Writing anything in `sdk/`, `automations/`, `desktop/`, or `client-core/` | Runtimes, strictness, the SDK's public surface, errors, logging, the Electron security rules, testing, packaging, the client core the web and phone apps share |
| `design-language.md` | Changing how anything in `web/`, `website/` or `native/` looks | One design language for all three, the phone with values and a structure of its own (ADR 0613): a shared core (tokens, the accent, focus, status, type, shape, motion, the decision ledger), then a section per surface with its adaptations, patterns and motion locks |
| `testing.md` | Writing or reviewing tests in any language, or making something faster | The coverage floor, the pyramid, what to test first, mocking, CI enforcement, test data, flaky tests, guard tests and measurement for performance changes |

A rule states what to do and why. When a rule and the code disagree, the
rule wins and the code is the defect; when a rule and the hard rules
below disagree, the hard rules win. If a rule fights the task
in front of you, say so and get the owner's sign-off before breaking it: a
silently broken rule is indistinguishable from one nobody knew about. A rule
that turns out to be wrong is changed in a pull request with the reason,
never worked around.

## The hard rules

These override everything else in this folder. If a practices file says something different,
these win.

1. Read the practices matching the work before writing code (the table above).
2. MCP-first, not MCP-only. The browser uses the HTTP/JSON gateway. The MCP
   server is for LLMs. Both are adapters over the same use-case layer, which
   is the single source of behavior.
3. SQLite is the spine. One file, one owner, WAL mode, FTS5. No Postgres. No
   dual-backend abstraction. Semantic search deferred.
4. The EventBus interface is the microservice seam. Domains communicate only
   through it. Today it is in-process channels; a broker adapter can replace
   it without touching a domain.
5. Coverage is a floor (80%), not a goal. Test error paths first. Exempt:
   `cmd/*`, generated code, wire types, `testutil/`, `t3rpctest/`, `harnesstest/`, `outboundtest/`, `components/ui/`.
6. No barrels. No `index.ts` re-exports. Import by full path.
7. Early return, no `else`, in Go and TypeScript alike.
8. Structured logging: `slog` in Go, console with a propagated `trace_id` in
   TypeScript. No `fmt.Println`, no `console.log` in production code.
9. Comments are sparse. The default is no comment; the code and its names
   carry the meaning. A comment exists only to say a why, a warning about a
   non-local consequence, or a pointer to context, and it fits on one line.
   Knowledge that needs more than one line is an ADR if it is a decision,
   otherwise it belongs in the tracker spec for the work. No comment restates
   the code. No change history ("previously", "per PR"). No commented-out
   code. No TODO without a tracking issue in `.scratch/`.
10. Web work obeys the Frontend Commandments. F1 to F7 in
    `practices/react-guide.md` are hard rules for anything in `web/`: Page,
    Feed, Section, Card; defensive ordering; shared display components; `&&`
    over ternary; no gratuitous `useState` or `useEffect`; no prop drilling;
    thin files. Implement against the rule, not against nearby code that
    predates it. Run the self-review checklist before calling web work done.
11. One design language across `web/`, `website/` and `native/`; extend it,
    never re-theme. `practices/design-language.md` is the spec for all three,
    and a screen that disagrees with it is the defect. Tokens only, no
    one-off colours: the one accent is `brand`, held to the roles the spec
    names, and status keeps its own hues. The phone keeps the names and the
    meanings with values and a structure of its own (ADR 0613). Fraunces is the
    one serif, for display headlines on the web and the site only; no script fonts. The token files (`web/src/index.css`,
    `website/src/styles/tokens.css`, `native/src/global.css`) carry the same
    names, the first two the same values; a design that needs a missing token adds it to each surface that uses it and to the
    token table in `practices/design-language.md`, never as a one-off class.
12. Tablet and desktop. Build `web/` at 768px first and verify at 768, 1024,
    and 1440px before calling web work done; phones are served by the
    Android app in `native/` (ADR 0080). `website/` stays mobile first: build
    at 320, 375, and 414px and verify at 320, 375, 414, and 768px.
13. Fast by default, and kept fast by a test. Lists page and filter by access
    in SQL, a client refreshes only what a frame names, and a background loop
    waits on the commit broadcast instead of polling. A performance fix ships
    with a before and after number from a production build and a guard test
    that counts something deterministic (`practices/testing.md`, section 10).

## Hit every surface

The most common defect in this repo is a change that works on the path you
tested and is missing everywhere else. Before calling a feature done, walk
this list and say which entries applied:

- UI page or component. The browser flow works at 768, 1024, and 1440px.
- HTTP gateway route. The browser and integrations reach it (ADR 0019).
- MCP tool. Agents are peers of the browser; a capability without a tool is
  half shipped. A list tool pages in SQL through its use-case, filters by
  access in the query, and joins the parity and row guards in
  `server/cmd/list_paging_test.go` (`practices/go.md`, section 17).
- Events. A `Topics()` entry naming the payload type, `make event-schemas`,
  and an outbox write, designed for publication (ADR 0044, ADR 0137). A new
  field goes beside the existing ones, never in place of one, and is
  followed by `make event-schemas`. A client that refreshes too much because
  a frame lacks an id is fixed by adding that id this way.
- Live WebSocket push, if the UI should update without a refresh. A new
  topic gets an audience rule in `liveRules` (that bridges it),
  `make live-topics`, a follower in the web
  domain's hooks file (`practices/react-guide.md`, The live topic contract),
  and a line in the `refreshes` of each phone query that shows the entity
  (`practices/native.md`, section 4).
- Both apps. Code the web and the phone app both need lives once in
  `client-core/`, with its tests beside it (`practices/typescript.md`,
  section 11); each app keeps only its adapter.
- Search, if the entity is indexed.
- Permissions. Enforced through the permission table, not assumed.
- Reverse states. If you added a way in, add the way out and the way to see
  it. Archive needs restore, close needs reopen. A one-way door is a bug.
- Docs. Check whether the change makes an ADR, `CONTEXT.md`, or a practices
  file inaccurate, and fix it in the same change.
- User guide. A feature added or changed updates its page under
  `website/src/content/docs/docs/guide/` in the same change, or adds one.

