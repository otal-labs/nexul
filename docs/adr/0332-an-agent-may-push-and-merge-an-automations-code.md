# An agent may push and merge an automation's code

Builds on ADR 0046, ADR 0047, ADR 0068, ADR 0171 and ADR 0236.

A person could push, merge and roll back an automation's code, save an automation secret and create a channel, over the
browser or the HTTP API. An agent could do none of it: the routes sat in `mcp_parity.txt` as `legacy`, and a paired
computer's token gets a 401 from the HTTP API. An agent asked to change an automation wrote the code and had to stop.

Decision: the existing tools carry it, plus one new tool.

- **`automation_update` takes the code and the secrets.** `push_version` lands pending, as every push does.
  `activate_version` merges the pending version or rolls back to an older one; `pending` names the pending version, so
  one call can push and merge. `set_secrets` and `delete_secrets` change the pool of the automation's workspace.
- **`automation_list` reads them.** With an id: its versions without code, one version's source, and its workspace's
  secret names. A secret's value never comes back, as in the browser.
- **`conversation_create`** creates a channel or voice channel. No tool could carry it: `conversation_update` takes the
  id of a channel that exists.
- **Merging is not kept for a person's own device (ADR 0309).** The owner decided it: an agent that writes an automation
  should be able to finish the job. The permission is the browser's, `automations:write`.
- **What that costs.** Merged code runs on the automations host, in one process with every other automation there, so an
  agent that may merge can read their tokens and secrets. A token with ask-first tools therefore asks before a push, a
  merge and a secret change. A workspace that wants a wall gives its automations a host of their own.

The `tools/list` budget rises for the new fields and the new tool.

Rejected: push over MCP and merge only in the browser, which leaves every change waiting on a click; and a tool of its
own for each of push, merge and secrets, which costs every session three more definitions.

Decided 2026-12-22.
