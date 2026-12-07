# AGENTS.md

Nexul: a self-hosted workspace (docs, tickets, chat, deploys) where agents are peers of the
browser. `README.md` is the one-page overview; `docs/adr/` holds the decisions. If your change
contradicts an ADR, say so instead of quietly overriding it.

## Judgment the checks can't make

- One behavior, two adapters. The HTTP gateway (browser) and the MCP server (agents) both call
  the same use-case; business rules live there, never in `handler.go` or `mcp.go`. A capability
  the browser has and agents don't is half shipped. Extend an existing MCP tool before adding one.
- SQLite is the only store. Lists page, sort and filter by access in SQL, never in Go after
  reading every row.
- Domains talk through the EventBus, not by importing each other (`internal/platform/boundaries` fails a new
  cross-domain import; adding an edge there is a design decision, not a fix).
- Fast by default: a client refetches only what a frame names; a background loop waits on the
  commit broadcast instead of polling. A performance fix ships with a guard test that counts
  something deterministic (requests, rows, statements) and fails when the fix is reverted.
- Test error paths first. Coverage (80%) is a floor, not a goal.
- Comments say only a why, in one line. Knowledge that needs more is an ADR.
- React: no `useState`/`useEffect` where derived values or the query layer do the job.
- Web is built at 768px first and checked at 768, 1024 and 1440px with a mouse, plus once at 768
  in a touch context (Playwright `hasTouch: true, isMobile: true`, asserting
  `matchMedia('(pointer: coarse)').matches`) and once in light mode. Phones are the native app. A
  UI PR's body ends with `Checked at: <widths> · <themes> · <mouse/touch>`, and one without a touch
  and a light entry is not done. `website/` is mobile-first. Design tokens only, no one-off colours.
- Before calling a feature done, check which surfaces it reaches: HTTP route, MCP tool, events
  (`make event-schemas`), live push (`make live-topics`), web and phone (`client-core/` for shared
  code), search, permissions, the way back out (archive/restore), and the user guide page under
  `website/src/content/docs/docs/guide/`.
- `.scratch/pre-release/` lists deferred concerns with "Surface when" triggers: if one matches
  your task, raise it before implementing.

## Gates

`.github/workflows/ci.yml` maps changed paths to jobs; run the same commands locally for the paths
you touched (Go: `make sqlc-check vet lint vuln` and the package tests; `web/`: `bun run
typecheck && bun run lint && bun run test`). Lint encodes the mechanical rules (no `else`, no
`console.log`/`fmt.Print`, no barrels); fix the code, never the rule.

Pull requests carry one topic and are squash-merged; the title is one sentence describing the
change from the code's point of view.
