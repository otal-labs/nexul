# AGENTS.md

Nexul: a self-hosted workspace (docs, tickets, chat, deploys) where agents are peers of the
browser. `README.md` is the one-page overview; `docs/adr/` holds the decisions. If your change
contradicts an ADR, say so instead of quietly overriding it.

## Judgment the checks can't make

- One behavior, two adapters. The HTTP gateway (browser) and the MCP server (agents) both call
  the same use-case; business rules live there, never in `handler.go` or `mcp.go`. A capability
  the browser has and agents don't is half shipped: each API route's MCP path is a row in
  `server/cmd/testdata/mcp_parity.txt`, which a test enforces.
- SQLite is the only store. Lists page in SQL (ADR 0140); `server/cmd/list_tools_guard_test.go`
  fails a list that reads every row without saying why it cannot grow.
- Domains talk through the EventBus, not by importing each other (`internal/platform/boundaries` fails a new
  cross-domain import; adding an edge there is a design decision, not a fix).
- Fast by default: a client refetches only what a frame names; a background loop waits on the
  commit broadcast (`boundaries/tickers_test.go` fails a new ticker until it says why it isn't a
  poll). A performance fix ships with a guard test that counts
  something deterministic (requests, rows, statements) and fails when the fix is reverted.
- Test error paths first. Coverage (80%) is a floor, not a goal.
- A comment is one `//` line, doc comments included, and says only a why. Two in a row is a defect: cut it to the one
  sentence the code can't show, or write an ADR.
- React: derive what can be derived and keep server state in the query layer; the react-hooks lint
  (web and native) fails a setState inside an effect.
- Web is built at 768px first, since phones are the native app (ADR 0080), and checked at 768, 1024
  and 1440px with a mouse, at 768 and 1024 by touch, and in light mode. The crawl gate
  (`scripts/ci.sh crawl`, `web/e2e/crawl.ts`) runs that matrix on the e2e seed for every web change
  and fails on touch targets, sideways scroll, covered or cut controls, contrast, names, focus and
  off-token colours; a person checks the rest: the design, motion, and states the seed doesn't
  reach. `website/` and the pages the server renders under `/pub/` are mobile-first: phones get
  them. A UI PR's body ends with the `Checked at:` line the crawl prints, naming ADR 0080 when it
  starts at 768. Lint rejects a colour literal; a palette class (`bg-red-500`) passes it and is still
  a one-off.
- Before calling a feature done, check which surfaces it reaches: HTTP route, events
  (`make event-schemas`), live push (`make live-topics`), web and phone (`client-core/` for shared
  code), search, permissions, the way back out (archive/restore), and the user guide page under
  `website/src/content/docs/docs/guide/`.
- `.scratch/pre-release/` lists deferred concerns with "Surface when" triggers: if one matches
  your task, raise it before implementing.

## Gates

`make ci` runs what `.github/workflows/ci.yml` runs for the paths you changed (both call
`scripts/ci.sh`); while iterating, run the touched package's tests. Lint encodes the mechanical rules (no `else`, no
`console.log`/`fmt.Print`, no barrels); fix the code, never the rule.

A change to access, stored data, secrets, outbound requests or a release gets a second reader before it merges, working
from `REVIEW.md`.

Pull requests carry one topic and are squash-merged; the title is one sentence describing the
change from the code's point of view. Master has a merge queue: `gh pr merge <n>` on a green pull
request queues it, and the queue tests it on top of master and what is ahead of it, so a branch that is
only behind needs no update. It has merged when `gh pr view <n> --json state` says `MERGED`.
