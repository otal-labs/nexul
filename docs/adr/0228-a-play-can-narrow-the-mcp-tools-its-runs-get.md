# A play can narrow the MCP tools its runs get

Every MCP tool definition goes out with every request a run makes, about 210,000 characters for 121 tools. A play that
only reads docs and files tickets pays for all of them, and a confused run can reach every tool its starter can.

Decision: a play has a toolset, one of three built in, and a run of a narrowed play reaches Nexul on a token of its own
that the MCP server holds to that toolset.

- **Three toolsets.** `full` (every tool, the default, and what every existing and built-in play keeps), `read_only`
  (every tool marked `ReadOnly`), and `tickets_docs` (writes on tickets, docs, memories, attachments and messages, since
  a ticket note is a `message_post`, plus reads of workspaces, projects, conversations, mentions, pull requests and
  skills). Each is a rule over the tool's name and hints in `mcptool.Toolset.Allows`, so a new tool lands in the right
  toolset without a list to keep. No narrowed toolset serves a tool marked `MintsCredential`, even a read such as
  `botwebhook_list`: a bot's webhook URL would keep posting after the run's token is revoked. Custom toolsets per
  project come later.
- **The server enforces it, not only the list.** The adapter builds one SDK server per toolset and serves each request
  the one its token names; a left-out tool is unknown there, so a call is refused as a protocol error, not just unlisted.
  A token naming a toolset the server does not know gets a server with no tools. The user's own permissions still apply
  on top: a toolset only takes tools away.
- **The token is the run's.** Its starter's run token (ADR 0210), now minted for a narrowed run on one's own computer
  too, on a provider instance of its own, carries the toolset. It is revoked when the turn ends and expires after 12
  hours at most, and it is refused by the HTTP API, the WebSocket and invitation acceptance, as a sign-in grant is, so
  it cannot step around its toolset there. A computer whose T3 Code cannot open such an instance refuses the run with
  the reason rather than run it unnarrowed. Startup revokes every run token still active, since no run outlives the
  process that would have revoked it; a run T3 Code carries on through a restart loses Nexul's tools from then on, and
  the provider instance it ran on stays until someone removes it in T3 Code.
- **A narrowed run starts no turn of its own.** A message it posts drops its @Agent mention, which would start a turn
  on its person's own computer and full token; a ticket note posted with `file` already starts none.
- **It bounds what the run calls, not what its changes set off.** A write it makes still fires the moments other
  plays wait on: moving a ticket to In progress starts that column's auto play, as its own play at its own toolset,
  for the person it runs as.
- **It bounds the MCP server a run is handed, not the computer.** Pairing writes the computer's own token, which serves
  every tool, in plain text into the provider's config (`~/.claude.json`, `~/.codex/config.toml`). A narrowed run's
  agent runs as the same OS user with a shell, so a run that goes looking can read that file and call Nexul with the
  full token. The toolset keeps the tool list small and keeps an ordinary run to its job; it is not a sandbox against a
  determined one on that computer. Closing that means every run on a token of its own and no token on disk (ADR 0210).
- **Approval gates.** Once ask-first tools land (approval gates per play), a run token must carry its starter's
  ask-first list as well as its toolset, or a narrowed run would skip the asks its person's computer token makes.
- **The trail records it.** A run keeps the toolset it started with, so its answers and follows stay held to it after
  the play changes; the trail shows it. The token's minted and revoked events carry it.
- `play_create` and `play_update` take `toolset`. `computer_mcp_token_create` does not: a computer's own token serves
  a person's chats too, and narrowing it is a different decision.
- `tools/list` and the other lists now carry `cacheScope: private`, since the list differs by caller.
- The `tools/list` budget rises by 40 characters for the new parameter, after cutting a sentence `play_update`
  repeated.

Measured with the guard test: `read_only` lists 43 tools in 53,348 characters and `tickets_docs` 29 in 49,456, against
121 and 210,653 for `full`.

`tickets_docs` also serves `account_get`, for the run's own account only: every prompt opens by calling it to check it
reaches Nexul, and without it each Tickets and docs run stopped at that step. It is served because the toolset's
definition serves it; no play's or token's stored toolset was rewritten, and another account's id, `account_list`,
`account_update` and `account_delete` stay refused. The opening check itself now tells a refused tool from an
unreachable Nexul.

Rejected: pruning the list only, which leaves every tool callable by name; per-tool lists per play, which a person must
keep in step with every new tool; and a toolset on the computer's own token, which would narrow the person's chats too.

Decided 2026-12-09.
