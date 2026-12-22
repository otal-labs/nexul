# A token can be held to projects, in the access layer

A personal access token carried all of its owner's permissions. Handed to an agent that works on one repository, it
reached every project the owner could see, so a mistake or a prompt injection could reach all of them.

Decision: a personal access token carries a list of projects. Empty, the token reaches every project its person can,
as before. Not empty, it reaches those projects and nothing else, and it composes with the token's ask-first tools
(ADR 0236) and a run token's narrowed toolset (ADR 0228): a token can be held to a project, narrowed and gated at once,
and each takes away on its own.

- **The access layer holds it, not each tool.** The request's actor carries the projects (`identity.Actor.Projects`).
  The layers every check reads (`workspaceLayers` in `internal/access`) treat a project outside them, and the workspace
  itself, as hidden, the Owner's included, so `Require`, `RequireProject`, `RequireStack`, `ProjectsWith`,
  `CallerProjects` and every list that filters by them in SQL drop what lies outside, totals included. A hidden project
  answers as one that does not exist: `project_get` now words a project someone is not in exactly as a missing one, for
  everyone. Instance areas, machines and computers answer no for such a token. The scope holds only checks about the
  token's own person: a check about who a notice reaches answers for that person as before.
- **A scoped token holds no workspace and no instance.** Chat, people, the inbox, mention search, meetings, plays,
  automations, bots, templates, roles, accounts, DNS, machines, computers and instance settings all reach beyond one
  project, so each is refused. That also leaves out a project's settings, stacks, deploys and repositories for now: an
  agent on a repository needs tickets, docs, memories, files, ticket threads and pull requests, and stacks reach
  machines shared across projects.
- **Every MCP tool is classified, in one table.** `inProject` in `internal/mcp/scope.go` serves a scoped token a tool
  only if everything it reaches sits in a project the access layer checks; every other tool answers that it reaches
  outside a project. A test over the full registry fails for a tool missing from the table, and for a minting tool
  marked as served. A served tool still answers through the access layer, so a ticket's blocker, a doc's clone source or
  a file copied from another project is refused or left out as for a person not in that project.
  `TestProjectScope_ATokenHeldToAProjectReachesNothingOutsideIt` aims every tool a scoped token is listed at another
  project, by its ids and from an in-scope project with its ids as references, and checks no answer carries any of it
  and nothing of it changed or was copied out.
- **Below the tool, chat refuses a direct message** (no project holds one) and a scheduled post, which a loop would
  send later with no scope. A ticket's, interview's, stack's or doc's thread is its project's: reading or starting one
  asks only the person's own membership of the workspace named, and the thread's own check holds the token, its
  project's for the first three and the doc's `docs:thread` for a doc's. A doc's thread was first refused outright, which
  left a token that edits a doc unable to read or answer the comments on it.
- **It works only on MCP**, as a token with ask-first tools does: the HTTP API and the WebSocket would reach routes and
  live frames no table classifies. So it cannot change its own scope, mint a token, pair or set up a computer, or open
  live frames, and the MCP minting tools are refused it in the table.
- **It starts no agent.** An agent turn runs on a person's computer, which holds its own unscoped token in plain text
  (ADR 0228), and reads the text the scoped token wrote, so the scoped token is the less trusted party:
  - chat refuses it an @Agent mention in any post, so `message_post`, a test report's text and a doc feedback report that
    joins an open ticket's thread all fail, saying why. `startsNoAgent` in `internal/mcp/scope.go` lists the served
    tools whose `toolRules` row can stand for `play_run`, and a test fails for one missing from it;
  - its changes start no auto play: a moment it sets off records the auto play's run as skipped, with the reason, so a
    person sees it did not run. To have auto plays react to an agent's changes, give the agent a token with no projects;
  - a mention is never steered into a turn under way that was opened under another held-to list, whose reply would
    answer it on that turn's token; it waits its own turn. That holds for every held list, a narrowed run's included.
- **Its projects still ride the chain.** Like its ask-first tools (ADR 0236), the request's held-to list carries them
  as `project:<id>` entries beside the tool names, on outbox rows, events, queue rows and trails, with no new column,
  and `MintRunPAT` mints any run token under such a list held to the same projects.
- **Every refusal reads alike.** The MCP adapter words every not-found or forbidden answer a scoped token gets the same
  way, whatever the use-case said, so naming something in another project by id or by reference answers exactly as
  naming something that never existed. Its own refusals (an @Agent mention, a schedule, a repository) are invalid
  requests, which say why.
- **A pull request it links is one of its ticket's project's.** The instance reads a linked pull request's state through
  its own connection and shows it on the ticket, so a scoped token may link only a repository of the ticket's project.
  The same hole for an ordinary member is a separate bug.
- **A token minted in its place keeps it.** Setting a computer up again mints its token with its newest token's
  projects, as it keeps its asks. A computer's token takes no scope by default: the person sets it on the token, like
  any other.
- **Changing it is consent.** Only the owner, signed in to a device as themselves (no token, no view-as), changes a
  token's projects, from its row in Settings → Security or `PATCH /api/auth/tokens/{id}` with `project_ids`, and may
  widen it as well as narrow it, since they could mint an unscoped token anyway. A project they cannot open is refused.
  `POST /api/auth/tokens` takes `project_ids` too, so a token can be held from the moment it exists.
- **The migration scopes nothing**: `personal_access_tokens.project_ids` defaults to `[]`.

What a scope does not bound, plainly:

- Runs started by outside moments (a pull request's failed check or requested change, a crash, an error rate) and
  schedule sweeps run on the computer's own token, and read text the scoped token wrote to its tickets and docs. An
  automation answering a scoped token's event may still start a run, unlike an auto play, but that run is held to the
  same projects (ADR 0236).
- It holds only MCP: the whole HTTP API, the WebSocket and live updates answer it `401`.
- Stacks, deploys, repositories, a project's settings, channels, mention search, plays and trails are refused whole,
  not filtered to its projects.

Later: action limits below the owner's, expiry dates, a scope on a computer's token by default, and serving a project's
stacks and deploys once machines can be held to it.

Rejected: a check per tool, which a new tool or an action under another tool's name walks around; a scope by
workspace, which still reaches every project in it; and serving the workspace's chat and people to a scoped token,
which would let it read what the project it is held to never held.

Decided 2026-12-10.
