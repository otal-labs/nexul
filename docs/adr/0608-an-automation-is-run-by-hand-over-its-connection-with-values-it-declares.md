# An automation is run by hand over its connection, with values it declares

Builds on ADRs 0046, 0236, 0291, 0293, 0332, 0500 and 0599.

An automation ran only when its event happened. When it missed one, or someone wanted it again on a certain thing, nobody
could start it. A dry run (ADR 0500) lists what the code would do and does none of it.

Decision: code declares `inputs`, in the shape of its `config`, and handles a run with `onRun`. A person presses **Run**
on the automation's page, an agent calls `automation_run`, and both reach one use-case.

- **What it asks for comes from the code.** The announce carries `run_inputs`, a JSON Schema as `config_schema` is, only
  when there is an `onRun` handler. It is kept on the automation; empty means no button and a refusal. A version without
  the handler takes it away again.
- **Checked before anything runs.** Unknown names, missing required values and values of the wrong type are refused
  naming the field. A picked project, channel or status must be one the caller can see, since the code acts as its
  creator, who may see more. There is no secret type: secrets come from the workspace's pool.
- **Handed over the live connection, between two events.** It is not an event in the log. Whoever started it is there to
  see it end, so a run cut off is stored as a crash and never delivered again, and one that can't start within 20 seconds
  is refused instead of happening later unwatched. So is one whose code changed what it asks for since the values were
  checked. It moves no cursor. Its steps are stored under its own run id.
- **The call waits up to 35 seconds for the end**, a handler's 30 and some, which with the wait to start stays under the
  minute MCP clients give a call. A longer run, one that pauses in a step, comes back with the outcome `running`, and its
  read answers from memory until it is stored. `running` is never stored, so no released client meets it in a list.
- **A permission of its own, `automations:run`.** Someone who tests can run an automation without a say in its code. As
  every new permission, only the Owner holds it until a role is given it. `automations:write` does not include it.
- **The run is the automation's, held to its caller.** It acts with the automation's token. A caller's ask-first tools
  hold the plays it queues and the events it writes, as an event's do (ADR 0236); its own API calls are not asked before,
  as no automation's are. A scoped token starts only an automation whose scopes it holds
  itself. An automation can't start another by hand, since two could start each other without end.
- **`automation_run` is always asked first** by a token with any ask-first tool, as `play_run` is: it runs code with
  values the caller chose. It is a tool of its own because starting work is never a side effect of an update. It raises
  the `tools/list` budget by 808 characters.
- **The run keeps who started it and the values** for the 30 days runs are kept, with the key shapes logs are
  masked for masked here too. Any other secret stays as typed, so the guide says to ask for none.
- **`ctx.runPlay` takes a `repository`**, which it otherwise reads from a git event, since a run by hand has none.

Rejected: an event in the log for each run, which would run it after a restart with nobody watching and need every
reader of the log to pass it over; letting `automations:write` run too, which would leave no way to see who may; and
holding the call until a long run ends, which clients give up on.

Decided 2026-12-27.
