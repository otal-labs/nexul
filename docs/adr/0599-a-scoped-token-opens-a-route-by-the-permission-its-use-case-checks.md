# A scoped token opens a route by the permission its use-case checks

Amends ADR 0043. Builds on ADR 0010 and ADR 0249.

An integration's or an automation's token was held to its scopes by the route's address: `<first part of the path>:<read,
write or delete, by method>`, with a list of exceptions. On 92 of 324 writing routes that was no permission the use-case
asks for. `workspaces:write` made roles, `instance:write` restored a backup, `chat:write` wrote a note on a ticket, and
`roles:write` opened nothing at all. Whoever picked scopes could not know what they gave.

Decision: a scoped token does what its scopes name, as a role holding the same permissions would, and nothing else.

- **One table.** `internal/platform/permissions/routes.go` names what each writing route's use-case checks (`Routes`, which
  the clients already read) and each read whose use-case checks something other than its address says (`ReadRoutes`). The
  gateway opens a route to a token holding one of the permissions in its row. Where a row says none, the address stands in,
  so there is still a scope for marking a conversation read.
- **The access layer holds it too**, as it does a token held to projects: `identity.Actor.Scopes` narrows every check
  about the token's own person (`withheld` in `internal/access`). That decides the rows where the target does: an upload
  to a ticket takes `tickets:write` and one to a doc `docs:write`, and removing a member takes both of its permissions. It
  is what an MCP tool would answer by as well, since tools call the same use-cases, though `/mcp` takes no scoped token.
  A role such a token makes holds nothing the token lacks. `channels:read` is left out: every member reads a channel until
  a rule says no, so no token is given it.
- **A test asks the use-case.** `TestRoutePermissions_AreWhatEachUseCaseAsks` sends every route as someone holding all
  permissions but its row's, and wants the refusal to name one of them. A route it can't bring to its check is listed with
  why, so a new route proves its row or explains itself.
- **What a person has without a permission, no scope stands for.** They own their computers, their booking page, their direct
  messages and the files in them, and an Owner is the Owner; the use-case asks them for no permission there. A row that
  names permissions beside `none` covers such a thing, and any of its scopes would have opened it. So a token never reaches
  a person's computer and never counts as the Owner: it writes no instance area's rules, hides no channel on the access page
  nor ends its setup, neither reads nor writes the rules of a private channel its person is not in, and gives away no role
  whose rules reach further than its scopes. A direct message takes `chat:read` or `chat:write`. A file in any conversation
  takes `attachments:read`, `attachments:write` or `attachments:delete`, and one in a direct message `chat:read` as well.
  `TestRoutePermissions_NoneIsItsPersonsAlone` tries every such row at the person's own thing, and fails for a new one until
  it says what that is. Which projects and machines an Owner's token reaches is still every one: a scope says what a token
  may do, not where.
- **It gives nothing it lacks**: not in a role, a rule or an invitation, nor as code. Pushing, merging and dry running an
  automation's code, and moving it to another host, runs it on that automation's token, and changing its settings steers
  what that token does, so the caller holds every scope of it.
- **Events follow the scopes too.** An automation is sent an event when its scopes hold the permission the event takes, by
  the table integrations are held to (ADR 0585), and then only of what its creator may read. Where the subject is something
  people wrote (a ticket, a doc or its thread, a memory, a message, source, a container's lines), its scopes hold the read
  of that as well: a play's run on a ticket takes `plays:read` and `tickets:read`, and `chat:read` alone hears no doc's
  thread. New integrations are held to the same. What its code subscribes to and is not sent is listed as `unheard`, on its
  page, in the list and over MCP, and the server logs it as the code connects. A shipped default hears its workspace, as
  before.
- **Few more routes open.** Many were closed to every token because their address is no domain. These now open, each by the
  permission it checks: releases, their tickets and their notes; ticket fields; reading the views shared in a project; the
  pages and pictures of visual checks; an error group's state; the machines one may deploy to and their load; changing a
  meeting; making, mailing and ending an invitation; and `DELETE /api/templates/{kind}`, which another route did already.
  `openedSince` in `server/cmd/route_scopes_test.go` says of each why it is safe, and a test fails for any other.
- **The rest stays closed**, by name in `internal/integrations/gateway.go`: accounts and sign-in, pairing, booking pages,
  previews, a person's saved views; what holds a credential or sends data out (mail settings, exports, git hosts, the MCP
  servers of plays, notification destinations, a connector's key); automations hosts, enrolling a machine and upgrading; and
  every `DELETE` under `/api/instance`, which takes away the audit log's settings, the backups' or the licence. Routes that
  take a person's own device refuse a token as they did.
- **The picker offers what a token can use.** A permission that opens no route to a token and that no event takes, such as
  `accounts:write` or `connectors:write`, is left out of `GET /api/integrations/scopes`. A domain's read always stays, since
  the picker opens the rest of the domain with it.

**A token made before keeps what it opened then.** Migration 0601 adds the entry `as_before:0599` to its scopes, and the
gateway then judges it by the old rule, kept as it was in `internal/integrations/scopes_before.go`; the access layer leaves
it alone. `server/cmd/testdata/scopes_before_0599.txt` is what each route took then, and a test walks every route over every
scope against it. The first plan was to add to each token the permissions its scopes had opened. That widens it: one route
let `chat:write` write a note on a ticket, and `tickets:write` in its place writes, moves and closes tickets; one let
`workspaces:write` restore an archived workspace, and `instance:write` in its place changes the whole instance. The other
way round, a stored `roles:write` that opened nothing would start making roles. No set of permissions equals what an old scope opened.

- The mark is no permission, so nobody can ask for it. Saving an integration's permissions drops it. An automation's scopes
  can't be changed, so an old one keeps the mark for life. A shipped default's come from the code and never carry it.
- A token with the mark mints only tokens with the mark, and can neither take a newer automation's token, push code to
  one, change its settings nor move it, which would open more. With those of its own time and the shipped defaults it does as before.
- It hears what its creator may read, as before.
- A route added later is judged for a marked token by its address, as every new route was.
- A rollback puts back the database from before the migration, as it does after any: the release before refuses to start on
  a newer one. The entry itself would do it no harm, since it is a scope no route asks for.

A stack's token (ADR 0520) is left as it was: each of its few routes already names the permission it takes.

What this leaves: no use-case checks `repositories:write` at all.

Decided 2026-12-25.
