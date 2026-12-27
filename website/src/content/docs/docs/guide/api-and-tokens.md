---
title: API and tokens
description: Call the HTTP API with a token, see what each token can do, and sign in a phone or desktop app.
sidebar:
  order: 13
---

The web app runs on the same HTTP/JSON API under `/api` that you can call yourself. The [MCP server](/docs/guide/mcp-server/) sits on the same rules, so a person, a script and an agent can each do exactly what their permissions allow.

## Calling the API

1. Open **Settings → Security**, and under **Personal access tokens** name a token and click **Create token**.
2. Copy it. It starts with `dep_` and is shown once.
3. Send it as a bearer token:

   ```sh
   curl -H "Authorization: Bearer dep_…" https://nexul.example.com/api/permissions/catalog
   ```

The list shows each token as **Active** with when it was last used, or **Revoked**. A personal access token carries exactly your permissions, or fewer when you [hold it to projects](#holding-a-token-to-projects), and lasts until you revoke it. Revoking cuts access at once. Use one for scripts, personal integrations and an agent's MCP connection.

Each paired computer also gets a token of its own, "Nexul MCP on <computer>", listed here and marked as the computer's. Un-confirming the computer's setup or removing the computer revokes it. It works only with MCP: the API answers it `401`, as it does a play run's own token, so a script that used it needs a personal access token instead.

Some settings take you, signed in to the web app, and answer a token `403`: a connector's credentials and app, the mail server, where backups go and the checks of a bucket, notification destinations and integrations are among them. A token can still read whether they are set.

A token with [ask-first tools](/docs/guide/mcp-server/#ask-before-a-risky-call) works only with MCP; the API answers it `401`.

### Holding a token to projects

A token for an agent that works on one repository need not reach your other projects. Before **Create token**, pick them under **All projects**; for a token you already have, pick them from its row. The row then reads **1 project** or **N projects**, beside when it was last used.

A token held to projects:

- sees only those projects in lists, searches and their totals, and answers anything else as not found, exactly as a project that doesn't exist;
- is served only the MCP tools that stay inside a project: tickets, docs, memories, files, a ticket's thread, pull requests and the shipped skills. Every other tool, such as chat, the inbox, plays, stacks, computers and instance settings, answers that it reaches outside a project;
- works only with MCP; the API and live updates answer it `401`, so it can't change its own projects or create a token;
- starts no agent: a post or a test report that mentions @Agent is refused, and a change it makes starts no auto play. The play's run shows as skipped, with the reason. To have auto plays react to an agent's changes, give it a token with no projects;
- links only pull requests of its ticket's project's repositories.

A scope does not bound everything:

- Runs set off from outside Nexul (a failed check, a requested change, a crash) and scheduled sweeps run on your computer's own token, and read what the scoped token wrote. An automation that answers a change it made may start a run, held to the same projects.
- The whole HTTP API answers it `401`; it works over MCP alone.
- Stacks, deploys, repositories, project settings, channels, mention search, plays and their runs are refused, not filtered to its projects.

Only you, signed in, change a token's projects, and you may widen them again. A token with none picked reaches every project you can. Over the API, `POST /api/auth/tokens` and `PATCH /api/auth/tokens/{id}` take `project_ids`. Setting a paired computer up again keeps its token's projects and ask-first tools.

An MCP client you [signed in](/docs/guide/mcp-server/#connect) is listed here too, under the name it gave and marked as a signed-in app. Revoke it like any other token.

Browse the API at `/swagger`, or fetch the OpenAPI document at `/openapi.json`. Both are built from the routes the server actually mounts.

## A token for an app you deploy

An app running as one of your stacks can file tickets, read docs or post in a channel without a token someone made by hand. In the stack's **Settings → Environment**, under **Nexul access**, switch on what it may do. It is off for every stack until you do.

- Every deploy puts a new token in the environment variable `NEXUL_STACK_TOKEN`, and the one before it ends when the new deploy is healthy. A deploy that fails or is cancelled ends its own token, and the containers still running keep theirs. When it had already replaced a container before it failed, that app has no working token until you deploy again. Changing a switch works at once; a stack that never had access gets its first token with its next deploy.
- A compose service gets the variable as it gets every other: name it under `environment`, as `NEXUL_STACK_TOKEN: ${NEXUL_STACK_TOKEN}`, or use `env_file: .env`. A service that uses it is recreated by every deploy, since the value is new each time. The build never sees it.
- The token works in the stack's own project and nowhere else, and never does more than the person who switched it on may do. If they lose a right, the app loses it; while their account is disabled or the workspace is archived, the token is refused; when they are removed from the workspace, the access ends, and someone else switches it on again.
- Whoever can deploy the stack can run code that uses it, so give it no more than the app needs.

| Switch | What the app may call |
| --- | --- |
| **Read tickets** | `GET /api/tickets`, `GET /api/tickets/{id}` |
| **File tickets** | `POST /api/tickets` |
| **Read docs** | `GET /api/docs`, `GET /api/docs/{id}` |
| **Suggest doc edits** | `POST /api/docs/{id}/change-requests`; the doc changes once a person accepts |
| **Post in a channel** | `POST /api/chat/conversations/{id}/messages`, for the channel you picked |

Every other route answers `403`, and MCP and live updates `401`. Past any of these limits the answer is `429`: writes, one a second after a burst of 30 and 500 a day (UTC); reads, two a second after a burst of 60.

A ticket filed at start, from a shell in the container:

```sh
curl -X POST https://nexul.example.com/api/tickets \
  -H "Authorization: Bearer $NEXUL_STACK_TOKEN" -H "Content-Type: application/json" \
  -d '{"project_id": "<project id>", "title": "Checkout answered 500 five times"}'
```

`project_list` over MCP gives the project's id. The ticket's reporter is the stack, and its text counts as a stranger's, as a bot's post does: agents read it as data, `@names` in it tell nobody, and it starts no auto play. It can't name a developer or a tester. An [automation](/docs/guide/automations/) subscribed to `ticket.created` does hear of it, so one that acts on new tickets should look at the reporter first: its `automation_id` starts with `stack:`. The [audit log](/docs/guide/audit-log/) names the stack for each change it makes.

The value is shown nowhere. **Settings → Environment** says who gave the access and when it was last used, or that it is stopped because their account is closed, and [Review access](/docs/guide/people-and-access/#review-access) lists the live tokens with your other credentials. **End access** ends every token of the stack at once, as deleting the stack or moving it to another project does; if a token leaked, end the access, switch it on again and deploy. Only a person in the web app can switch access on. An agent sees it in `stack_get` and can end it with `stack_update`.

A stack made from a template, one outside every project and a branch copy get no token. A stack that already sets `NEXUL_STACK_TOKEN` itself has to drop that variable first.

## Permissions

A permission is `<domain>:<action>`, where the action is `read`, `write` or `delete`, or a verb such as `plays:run` (what a token needs to start a play) or `stacks:logs`. Roles, tokens and agents are all checked against the same list:

```
GET /api/permissions/catalog
```

An integration's or an automation's token does what its permissions name and nothing else: each route opens on the permission the app itself checks for that action, whatever its address is. Making a role takes `roles:write`, not `workspaces:write`; restoring a backup takes `instance:restore`, not `instance:write`. Where what you act on decides, so does the permission: attaching a file to a ticket takes `tickets:write`, to a doc `docs:write`. An action of your own that no permission covers, such as marking a conversation read, takes the area's plain one, here `chat:write`. A direct message takes `chat:read` or `chat:write`, and a file in a conversation `attachments:read`, `attachments:write` or `attachments:delete`, with `chat:read` beside it when the conversation is a direct message.

What such a token can't do, whatever it was given:

- hand out more than it holds: a role, an invitation or a rule it makes gives only permissions it has, and it pushes code only to automations holding no more scopes than it does, and changes the settings of only those and moves only those to another host;
- act as you where you need no permission: reach or share your computers, change your booking page or your saved views, or do what only an Owner does;
- manage accounts, enroll a machine, upgrade the instance, delete one of its settings, or touch mail settings, exports, git hosts, notification destinations or the outside MCP servers of plays;
- reach the MCP server.

An answer `403` names the permission that is missing and says the token was not given it. Integrations and automations made before the release that brought this keep what they could do: `as_before:0599` among their `scopes` marks them, and saving an integration's permissions again takes the mark off.

Each permission in the catalog has an area: `project`, `workspace` or `instance`. Most take their domain's, but `projects:create` and `memories:template` are workspace permissions, since creating a project and editing the workspace's Interview template happen outside any project. The catalog's `instance_areas` lists the [instance areas](/docs/guide/people-and-access/#instance-permissions) a rule may sit on, each with its `key`, `label` and the `actions` its rules may set.

- Edit roles, and give them to people, in **Access → Roles and people**. Every workspace has an **Owner** role that holds everything and can't be removed; every other role is yours to define.
- A role's project areas count only inside the projects a member is in, and each project's rules say who is in it, by role or by name. See [People and access](/docs/guide/people-and-access/).

`GET /api/workspaces/{workspaceID}/me` lists the roles the caller holds there in `roles`, and `role_name` joins their names for a client that reads one. `permissions` holds what they hold outside any project, an instance permission only when the server would allow it, which being the Owner of another workspace than the instance's own doesn't give. `projects` lists each project they're in with the project-area actions they hold there. For someone who may create projects, `new_project_actions` lists the project-area actions they will hold in a project they create, which their roles give them there. `restricted` is true for everyone but the Owner, so a client from before projects were opt-in answers each project from that list. `GET /api/team` lists each person's `roles` per workspace the same way, with `role_name` joining them. `GET /api/permissions/explain` says what decided each of a person's permissions on a doc, play, or project; see [Why someone can or can't](/docs/guide/people-and-access/#why-someone-can-or-cant).

The member routes under `/api/workspaces/{workspaceID}/members` take `role_ids`, the roles to give or, on `PATCH`, the whole set, which may be empty; `role_id` still works as a set of one. An invitation's grants take `role_ids` and list `roles`. `GET /api/permissions?resource_type=project&resource_id=<id>` lists a project's rules, each naming a person or a role, for someone holding `projects:access` there; `resource_type=instance_area` with an area's key lists that area's rules, for the instance Owner. `instance_permissions` on `GET /api/auth/me` lists each instance permission you hold on at least one instance area. `instance_owner` there says whether you are the instance Owner, who alone sets those rules. The per-person fields `allow`, `deny`, `every_project` and `project_access` still parse and read as empty; a non-empty value is refused with a message naming what replaced it.

To copy a custom role into another workspace, choose **Clone to workspace…** in its **…** menu in **Access → Roles and people**. That takes `roles:clone` in this workspace and `roles:write` in the other. A clashing name gets a suffix, so `Editors` arrives as `Editors (copy)`. Over the API it is `POST /api/workspaces/{workspaceID}/roles/{roleID}/clone` with `{"workspace_id": "<target>"}`; over MCP, `role_update` with `clone_from_id`.

## Integrations and outgoing webhooks

An integration is a service of yours that receives events and calls the API back. Add one under **Settings → Connectors → Integrations**: give it a name, the webhook URL its events go to, if it should hear any, and what its token may do. The dialog then shows its token (`dit_`) and its signing secret, once; copy both. In the row's **…** menu, **Events** picks what it hears, and says why when the last delivery failed; **Permissions** changes what its token may do and so what it hears; **Retry failed** sends again what its service never took; **Remove** stops its token and its events at once. The row says when something was last delivered and how many deliveries failed. An integration whose adder's account is disabled reads **Stopped**.

The tab shows to whoever holds `integrations:read`; adding one and picking its events take `integrations:write`, removing one `integrations:delete`, all of which the Owner has. The same goes over the API with `POST /api/integrations`, from your own signed-in session only: a personal access token, an agent's sign-in and viewing as someone are refused with `403`, here and when you subscribe it to events. Its token has only the permissions you grant, from the same values as the catalog. A message it posts never starts an agent: its `@Agent` stays plain text, so it neither starts a chat turn nor names a play to run.

```
GET /api/integrations/scopes
```

Events arrive as signed HTTP POSTs:

- `X-Nexul-Signature` holds `sha256=<hex>`, an HMAC of the body keyed with the integration's webhook secret. Check it before trusting the payload.
- `X-Nexul-Delivery-Id` is unique per delivery. A failed delivery is retried, so use it to drop duplicates.
- An event is sent only when the person who registered the integration may open what it is about: nothing of a project they can't open, or of another person's sign-ins or tokens. Once their account is disabled or removed, nothing is sent.
- Nothing from a direct message, a private channel or a meeting is ever sent.
- Pick events in the app, or subscribe with `POST /api/integrations/{id}/subscriptions` and a `topic` from the event catalog. A name that isn't in it is refused with the nearest ones.
- **It hears only the kinds of events its permissions cover**: ticket events take `tickets:read`, doc events `docs:read`, deploy events `deploys:read`, sign-ins `accounts:read`. The catalog names each topic's in `permission`, and subscribing to one it doesn't hold is refused with the permission that is missing. When its permissions no longer cover an event it is subscribed to, that event isn't sent: its row says how many, **Events** names each with the permission it needs, and `GET /api/integrations/{id}` lists them in `unheard`.
- Change its permissions under **…** → **Permissions**, or with `PATCH /api/integrations/{id}` and `scopes`. It counts from the next event and call on; events it wasn't sent meanwhile don't come later. Its token acts as whoever added it, so only they or the Owner can, from their own signed-in session.
- Deliveries go to public internet addresses. A webhook URL on a private network or on the server itself is reached only while the Owner allows private-network targets in **Settings → Instance**; a cloud's metadata address and other link-local addresses never are. Redirects are not followed. A refused delivery is not tried again by itself: `GET /api/integrations/{id}/deliveries` shows it as `dead`, with the rule that refused it in `last_error`. The list shows each payload to people who may read the event, and only ids to others.
- A delivery is tried 8 times, over about two minutes, and then waits as failed. **…** → **Retry failed** sends an integration's failed ones again, as does `POST /api/integrations/{id}/deliveries/retry`; both take `integrations:write`. An agent finds them under `integrations` in `dead_letter_list` and passes `integration_id` to `dead_letter_replay`. Each is checked again as it goes out, so one that whoever added the integration may no longer read isn't sent. While that person's account is disabled, nothing is.
- A finished delivery stays in the integration's list for 45 days. One still being retried stays until it ends.

Every event has a versioned JSON Schema in `GET /api/events/catalog`. A list in a payload is always an array, `[]` when empty, never `null`. Every change made through the API or by an agent over MCP, with a token or a session, is recorded in `GET /api/audit` and kept 45 days, longer with an enterprise key, which can also stream it to your log store (see [Audit log](/docs/guide/audit-log/)). Reads are not recorded. Published events and the records that stop an event from being handled twice are kept 45 days too, except that an enabled automation that has not yet read an event keeps it.

## Signing in a phone

1. In **Settings → Security**, click **Generate code** on the **Phone app** row of **Connect a device**.
2. Open the Nexul app on your phone and scan the QR code.

The code works once, for two minutes. Only a signed-in device can make one, never a token, so no agent can sign a phone in. **Signed-in devices** lists every browser, desktop app and phone on your account. **Sign out** one, or **Sign out everywhere else**.

## Connection tokens

A connection token points a client at your instance without you typing its address. It holds the instance URL and a few settings, nothing about you, so it isn't secret. Copy one with **Copy connection token** on the **Desktop app** row of **Settings → Security**, and paste it into the [desktop app](/docs/guide/desktop-app/).
