# A play run on its starter's own computer reaches Nexul with its own token

Amended by ADR 0614: the run goes on the person's own provider where it can, and the copy is what is left for the rest.

ADR 0257 left one gap: a play run with every tool, on its starter's own computer, used that computer's token, so its audit rows
said `computer` and could not tell the run from the person's own agent. The token of a run could only be given on a provider
instance of its own, and a thread loses its history with the instance (ADR 0510). So the most common run stayed unnamed.

Decision: such a run gets a token of its own, on one lasting copy of the person's Claude provider that every run there shares.

- **The agent asks for its headers.** The copy's launch arguments replace the `nexul` MCP server with one whose
  `headersHelper` is the Nexul app on the computer. Claude Code runs it as it connects, and once more when a call is refused, with
  `T3CODE_THREAD_ID` in its environment. The app keeps each run's token in a file named after the thread and answers with it. With no
  run on the thread it answers with the person's own header, so their messages there go on as `computer`. It does so only when
  their settings name the same Nexul as the copy: a computer set up for another one since holds that one's token.
- **One copy, one session.** The copy has the person's home folder, so a thread moves to it and back with its history. The person's
  other MCP servers stay. A copy that also holds rules (ADR 0510) is another one, and so is the one of a turn with rules and no run.
- **The token is what the computer's was.** It asks before the same tools and is held to the same projects. Holding the computer's
  token tighter reaches the runs going there, and revoking it revokes theirs; setting the computer up again replaces only its own. A computer whose token was revoked starts no play run.
  It differs in one thing: like any run's token it can't create a credential, which would outlive the run.
- **A thread that was the person's in between.** Claude Code keeps the headers it connected with, so a message of theirs between two
  runs would leave the second one calling as the computer. The app therefore names the thread beside the person's header
  (`X-Nexul-Thread`), and Nexul refuses the computer's token on a thread where a run with a token of its own goes. The app is asked
  again and answers with the run's. The header can only have a call refused, so nobody gains by sending it.
- **It lives as long as the run.** `play.run_finished` takes it off the computer and revokes it. An end takes the
  tokens made before it, by id, whatever the run does by the time it is heard: a run continued since keeps its new one. A turn that ends on a question, a
  lost connection or a restart of Nexul ends nothing: startup now keeps the tokens of runs still going. Seven days is the limit for
  one nobody ended; a run still going then is refused rather than named as the computer. The oldest token on a thread is the one handed out, so a run queued behind another lends it no name.
- **The computer is told which runs go, not which ended.** Each token put there, each run's end and each time the computer connects
  names the tokens still live, and the app lets go of every other. One revoked while the computer was away
  never stands before the next run's.
- **No falling back.** A token that can't be read or put there stops the run, and never becomes the computer's. A computer on T3 Code's
  older orchestrator, or with a Nexul app too old for this, is passed over with the reason, so an auto play may still go to another.
  An answer to a waiting run waits for the app to update instead of failing the run.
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

A run Nexul gave up on is over too: one it could not find again after a restart, because the computer was away as well, is
followed again once the computer is back, and what it does from then on is the computer's.

Work an agent left in the background goes on after its run is over, and is the computer's from then on. So is a thread a run starts
itself with T3 Code's own tools: it has an id of its own, which names no run.

Decided 2026-12-27.
