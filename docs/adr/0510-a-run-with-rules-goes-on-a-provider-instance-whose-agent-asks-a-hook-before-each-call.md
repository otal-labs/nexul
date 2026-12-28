# A run with rules goes on a provider instance whose agent asks a hook before each tool call

A play tells its agent what it may do in the prompt, and a prompt is not a control. A workspace may now keep rules, such as
refusing `git push * master`, that are checked on the computer before each call.

Two things were settled first. Only the runs Nexul starts are held; what a person does in T3 Code themselves is never checked.
And a run's rules are copied to its computer as it starts and checked there, so they hold while Nexul is away.

The hard part is reaching only Nexul's runs. T3 Code takes no settings on a thread or a turn, and a play's agent and a person's
own share one provider, one home folder and one Claude settings file.

## The ways compared

Read in T3 Code 0.1.16's source and Claude Code's documentation, and tried with Claude Code 2.1.354 on a scratch T3 Code server
whose model was a local stub.

| Way | A run without rules | A run with rules | A person's own session | Can the run undo it |
|---|---|---|---|---|
| An instance per run, removed at its end (as ADR 0210) | unchanged | loses its session: T3 Code resumes one only on an instance that is there | untouched | no |
| **One lasting copy of the provider, with the hook in its launch arguments** | **unchanged** | **keeps its session both ways: 0.6 s to make it once, 0.05 to 0.1 s a turn after, about 12 ms a call** | **untouched** | **no** |
| A hook in the person's Claude settings, which looks up whether the session is Nexul's | unchanged | keeps its session | every tool call starts a program that receives it, and their file is edited | by editing the file, for its next session |
| `.claude/settings.local.json` in the run's worktree | unchanged | a run in the project's own folder has no worktree; T3 Code makes one and starts in one step, with no moment to write it | anyone working in that folder is held | by editing the file, for its next session |
| T3 Code's supervised mode, answered by Nexul | unchanged | every call waits on the network, and a Nexul that is away stops the run | untouched | no |
| Claude's managed settings | unchanged | needs root | held as well | no |

The second way works because Claude keeps its sessions in its home folder and T3 Code lets two instances with the same home
resume each other's (`restart_and_resume`). One thread went to the copy and back with its whole history and its MCP servers. The
missing tools of #1745 came from an instance with `--strict-mcp-config`, which this one does not have.

## Decision

- **A rule only refuses.** It is a kind and a pattern: `command`, matched on the first words of every command in a line, or
  `path`, a file or a folder and all in it. Nothing allows, so a project's rules add to the workspace's and none loosens another.
  Holding a call until a person agrees is left out: an unattended run has nobody to ask.
- **Who.** `plays:rules`, a new permission only Owners hold until a role is given it. An agent may add one with
  `workspace_update`, an ask-first change; taking one off needs a person's own device, so an agent never loosens what holds the
  next one. Everyone who reads plays reads the workspace's rules, and a project's only the people in it.
- **The copy of the rules is a file named after the T3 thread**, in a folder of the computer's own id, since one home folder can
  hold the Nexul app of two instances. It is written right before the prompt goes out, and a run it can't be written for does not
  start.
- **The hook is a shell line that looks for that file first**, with `T3CODE_THREAD_ID`. With no file, a person's own thread or a
  run's that is over, it passes without starting anything, so removing the Nexul app locks nobody out. With one it asks the app,
  and any answer but success stops the call: a missing binary, bad input, or, from Claude Code 2.1.295, a check that hangs
  (`onFailure`). On an older one a hung check lets the call go after ten minutes. Windows gets the line in PowerShell.
- **It reaches Claude with `--settings`**, which outranks every settings file a run could write; `disableAllHooks: false` rides
  along for the same reason.
- **A run is shown as checked only once its agent was seen to ask.** One that calls a tool without asking is stopped and says why:
  an organization's `allowManagedHooksOnly` switches such hooks off, and nothing else would tell.
- **Refused where it can't be held.** With a rule in force, a run on Codex or another agent does not start, nor does one on a
  provider with a secret setting T3 Code won't give back, with a `--settings` of its own, or on a computer whose Nexul app or
  T3 Code is too old. Running it unchecked beside a list of rules would look like it was held.
- **A held run can't set another agent going, or itself later.** T3 Code's tools that start or message another thread are refused,
  since nothing would check that thread, and so are Claude's schedulers, which T3 Code says nothing of. Claude's own subagents run
  under the same hook. So does the command of a tool that runs one elsewhere, such as `command_run`, or later, such as a stack's
  job, wherever in the tool's input it is.
- **A run can't free itself by tidying up.** Naming the rules' folder is refused, and so is moving or removing a folder above it.
  Some spellings still get there: `cd && rm -rf .nexul`, a brace list such as `rm -rf ~/{.nexul,x}`, `find ~ -exec rm`. The hook
  can't tell such a thread from a person's own and passes its calls. So Nexul asks the computer whether the file is still there as
  the run's steps come in, at most every ten seconds, and stops the run when it is not; one that ended first says its last calls
  may not have been checked.
- **What was refused goes on the run's trail**, its command masked on the computer before it is sent.
- **The rules leave with the run, once nothing can wake its agent.** T3 Code runs an agent again when a command it left in the
  background ends or its question is answered there, so a session with either keeps its rules past its turn. A restart or a lost
  connection takes nothing off: the run is followed again. Nexul keeps a row per held session; a computer that was away drops
  what is over as it connects, and after a week whatever nobody followed or never stopped. A trail that said its calls are checked says so when
  they no longer are.
- **An answer goes on as its run started**, under the rules it had or under none, whatever was added since.
- **The provider copy is never deleted.** T3 Code refuses the next message on a thread whose provider is gone, and moving the
  thread first loses its history (tried on 0.1.16). So it stays when the last rule goes, where the hook passes everything, and
  when the computer is removed from Nexul it loses the hook and keeps its threads.
- **Setting a computer up is not held.** That turn belongs to no project and writes the settings a run works from.

Off by default: no rule, no copy, no hook, and a run asks its computer nothing more than before.

## It is not a sandbox

It stops mistakes, not an attacker, and the settings page and the guide say so. The agent runs as the computer's own user. A
script it writes, a `claude` it starts, or `rm -r -f` for a rule on `rm -rf` does what the rule refuses, and a search across a
folder can print a refused file's lines. The matcher reads quotes, `&&`, `$(…)`, `sh -c`, `sudo`, here-documents, and what
PowerShell and `cmd` are given to run, so an agent that is not trying to get round it does not by accident. A command it can't
read, encoded or nested too deep to finish soon, is refused whatever the rules.

## Left for later

Rules a computer's owner adds for every run on it, which can only be stricter and so fit the same list; rules per play or role;
and Codex, which has hooks of its own.

Decided: 2026-12-22.
