# A play run on its starter's own computer reaches Nexul with its own token

ADR 0257 left one gap: a play run with every tool, on its starter's own computer, used that computer's token, so its audit rows
said `computer` and could not tell the run from the person's own agent. The token of a run could only be given on a provider
instance of its own, and a thread loses its history with the instance (ADR 0510). So the most common run stayed unnamed.

Decision: such a run gets a token of its own, on one lasting copy of the person's Claude provider that every run there shares.

- **The agent asks for its headers.** The copy's launch arguments replace the `nexul` MCP server with one whose
  `headersHelper` is the Nexul app on the computer. Claude Code runs it as it connects, and once more when a call is refused, with
  `T3CODE_THREAD_ID` in its environment. The app keeps each run's token in a file named after the thread and answers with it. With no
  run on the thread it answers with the person's own header, so their messages there go on as `computer`.
- **One copy, one session.** The copy has the person's home folder, so a thread moves to it and back with its history. The person's
  other MCP servers stay. A copy that also holds rules (ADR 0510) is another one, and so is the one of a turn with rules and no run.
- **The token is what the computer's was.** It asks before the same tools and is held to the same projects. Holding the computer's
  token tighter reaches the runs going there, and revoking it revokes theirs. A computer whose token was revoked starts no play run.
  It differs in one thing: like any run's token it can't create a credential, which would outlive the run.
- **It lives as long as the run.** `play.run_finished` revokes it and takes it off the computer. A turn that ends on a question, a
  lost connection or a restart of Nexul ends nothing: startup now keeps the tokens of runs still going. Seven days is the limit for
  one nobody ended. The oldest token on a thread is the one handed out, so a run queued behind another lends it no name.
- **No falling back.** A token that can't be read or put there stops the run, and never becomes the computer's. A computer on T3 Code's
  older orchestrator, or with a Nexul app too old for this, is passed over with the reason, so an auto play may still go to another.
- **Only Claude.** No other agent asks a command for its headers, so a run on another agent keeps the computer's token and its
  rows say `computer`.
- **Chat stays the computer's.** A mention in chat is the person's own agent, and has no run to name.

Refused as before for a copy: a provider with a secret setting T3 Code won't give back, or, new here, with an `--mcp-config` launch
argument of its own.

Tried with T3 Code 0.1.17 and Claude Code 2.1.354 against a stand-in model: a first run, a second on the same thread, two at once,
Nexul restarted in the middle of both, and a person's own message on the thread afterwards. Each run's rows named it, and the
person's said `computer`.

Rejected: an instance per run, which costs the thread its history; one token in the copy's environment, which all runs there would
share; and a header with the thread's id beside the computer's token, which whoever holds that token could set to any run.

Work an agent left in the background goes on after its run is over, and is the computer's from then on.

Decided 2026-12-27.
