---
title: Rules for agents
description: Refuse commands and files to the runs Nexul starts, checked on the computer before each tool call.
sidebar:
  order: 10
---

A play's instructions ask an agent not to push to master. A rule refuses it: the agent's computer checks each tool call before it runs, and a refused one never does.

**Rules stop mistakes, not an attacker. They are not a sandbox.** The agent still runs as the computer's own user, so a script it writes, or the same command spelled another way, can do what a rule refuses.

A workspace starts with no rules, and then nothing is checked and no run changes.

## Add one

Open **Configuration → Rules for agents** and press **Add rule**. A rule refuses one of two things:

- **Command**, by its first words. `git push * master` refuses `git push origin master`; `*` stands for any words between. Each command of a line is checked, so `cd shop && git push origin master` is refused too. So is a command the agent hands to Nexul to run elsewhere: in a container, or as a stack's scheduled job. A folder before the name doesn't count: `./deploy.sh` refuses that script from any folder, and as `bash ./deploy.sh` or `source ./deploy.sh`. For `git push`, `HEAD:master`, `+master` and `refs/heads/master` count as `master`.
- **Path**, a file or a folder and everything in it. `.env` refuses that file in every folder, `~/.ssh` that one folder. It holds for reading and writing, and for commands that name the path. A bare word such as `build` counts as a path only where a file of that name is, so a rule on `build` refuses `npm run build` only next to a `build` folder. **Try a command** can't see your files, so it says **Refused where that file exists**.

A rule covers every project or one. All of them only refuse, so a project's rules add to the workspace's and never loosen them. Type a command under **Try a command** to see which rule would refuse it before you save.

Changing rules takes `plays:rules`, which only an Owner holds until a role is given it. Runs that have started keep the rules they started with.

## What changes for a run

Know these before you add the first rule:

- **Claude only.** While a rule covers a project, a run there on Codex or another agent doesn't start, and says why.
- **The computer has to be able to hold it.** The Nexul app on it, and T3 Code, must be up to date. A Claude provider with a secret setting in T3 Code, or with its own `--settings` launch argument, can't be used.
- **A new provider in T3 Code.** The first such run adds one named **Claude (Nexul rules)** on its computer, a copy of yours. Threads move to it and back with their history. Leave it there: T3 Code refuses the next message on a thread whose provider was deleted. It stays when the last rule goes, and when you remove the computer from Nexul, renamed **Claude (from Nexul)** and with nothing of Nexul left in it.
- **One thread.** The run can use Claude's own subagents, but can't hand work to another T3 Code thread, or schedule work for later, which nothing would check.

What you do in T3 Code yourself is never checked or reported, on your own computer or a shared one. A message you type into a run's thread while it is going is part of that run.

## What you see on the run

Its steps say **Checked against 2 rules before each tool call**. A refused call is followed by the rule and the command, with secrets masked. The agent hears which rule stopped it and goes on with the rest.

If Claude turns out not to be checking its calls, the run is stopped and says so. An organization's Claude settings can switch such checks off.

The rules are on the computer from the start of the run, so they hold while Nexul can't be reached. They leave it when the run ends, or once a command it left running, or a question it asked, is over. If a run goes on after that, its steps say it is not checked any more.

A run that is waiting on your question when you add the first rule goes on without rules, as it started.

## What a rule can't see

- The same thing written another way: `rm -r -f` for a rule on `rm -rf`, or a bare `git push` while on master for a rule on `git push * master`.
- A search across a whole folder can still show lines from a refused file.
- A script or a program that does the thing itself.
- A second `claude` the agent starts from its shell.
- A check that hangs, on Claude Code older than 2.1.295: after ten minutes the call goes ahead. From that version on it is refused.

## Agents

`workspace_list` with an id returns `agent_rules`, and `try_command` says which one would refuse a command. `workspace_update` `add_agent_rule` adds one, always asked first for a token that asks. Only a person removes one, in the web app.
