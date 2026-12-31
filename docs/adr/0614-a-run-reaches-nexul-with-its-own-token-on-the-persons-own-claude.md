# A run reaches Nexul with its own token on the person's own Claude, not a copy of it

ADR 0606 gave a play run a token of its own through a lasting copy of the person's Claude provider in T3 Code. The copy shows in
T3 Code's settings as a second Claude with the same plan, and people read it as a second subscription. T3 Code can't hide one.

Decision: the Nexul app adds its `headersHelper` to the `nexul` server in the person's own `~/.claude.json`, and the run goes on
their own provider. The rest of ADR 0606 stands: the app answers with the run's token on a run's thread and with theirs elsewhere.

- **Checked before each run, written once.** The app changes that one key, under the lock Claude Code takes for its own writes.
  Setting the computer up again writes the entry afresh, and the next run adds the helper back.
- **Their own headers stay in the entry.** Other tools read them, and with the app uninstalled Claude Code goes on with them.
  Removing the computer from Nexul takes the helper out.
- **The copy stays for what this can't carry**: a run held to rules (ADR 0510), which needs launch arguments; a provider with
  another home folder or MCP servers of its own; settings with no `nexul` server for this Nexul, with a helper of the person's, or
  with a project's own `nexul`; and a Nexul app older than this.
- **An existing copy is not deleted.** T3 Code refuses the next message on a thread whose provider is gone (ADR 0510).

The cost: Claude Code goes on with the static headers when a helper fails, so a run whose helper can't start or takes over
10 seconds is named `computer`, which ADR 0606 never allowed. Such a run may
also create credentials, which a run's own token can't. A token that can't be read is answered with one Nexul refuses. A
session already open when the helper is first added keeps the headers it connected with until it is opened again, and a
`nexul` server in a repository's `.mcp.json` that the person approved is used before theirs. A T3 Code service started with a
`CLAUDE_CONFIG_DIR` the Nexul app doesn't have reads other settings than the app writes: its runs are named `computer` too, or have no
Nexul tools if those settings name no `nexul` server. T3 Code doesn't say so. As before, a `nexul` server in T3 Code's own MCP list is used before either.

Rejected: the helper in the launch arguments of the person's own provider, since T3 Code closes every open session of a provider
whose launch arguments change; and moving their token out of `~/.claude.json`, which would close the first gap but leave them and
other tools without Nexul whenever the app is gone.

Decided 2026-12-31. Tried with Claude Code 2.1.358.
