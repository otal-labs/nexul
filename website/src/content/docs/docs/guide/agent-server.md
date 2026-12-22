---
title: A server for agents
description: Pair a Linux server as a computer so plays run at night with every laptop shut, know what an agent on it can reach, and take it away again.
sidebar:
  order: 9
---

Plays run on [paired computers](/docs/guide/paired-computers/), so when your laptop is shut they wait. Pair a server too, and an auto play at 3am has somewhere to run.

**This is not a sandbox.** An agent runs as an ordinary user on that server, with full access to whatever the user can reach, and nobody approves its commands. A run there gets no container and no machine of its own. So use a server that does nothing else, and keep off it what an agent must not touch. [What a run can reach](#what-a-run-can-reach) is the list.

The server is your own computer in Nexul: its runs act as you, and nobody else uses it unless you [share it](#share-it-or-not).

## What you need

- **A Linux server with systemd**, amd64 or arm64, that you can `sudo` on. Not the server Nexul runs on, and not one with a [runner](/docs/guide/runners/) that deploys: that runner is root.
- **Memory:** T3 Code and the Nexul app take about half a gigabyte while idle, and each agent about 300 MB on top. Your project's own build, tests and browser usually take far more, once for every run at the same time. See what they take on your laptop and multiply.
- **Disk:** about 2 GB for the tools, then a checkout with its dependencies for each project. With a worktree per run, each run adds another copy, and Nexul doesn't delete them.
- **An account for the agent**, such as Claude Code or Codex. Every run on the server uses this account, whoever starts it. The provider's own terms decide whether you may use it on a server or for teammates; Nexul doesn't check.

The server opens its connection to Nexul itself, over HTTPS, so it needs no open port.

## Set it up

### 1. Make a user for the agent

From your own account on the server, on Debian or Ubuntu:

```sh
sudo useradd --create-home --shell /bin/bash agents
sudo apt-get install -y git gh curl
```

The user has no password, so nobody logs in as it, and no `sudo`. Don't add it to the `sudo` or `docker` group: either one makes it root.

### 2. Install the agent and sign in

Become that user:

```sh
sudo -iu agents
```

Install the agent you use, then leave and come back so the shell finds it. For Claude Code:

```sh
curl -fsSL https://claude.ai/install.sh | bash
exit
sudo -iu agents
claude auth login
```

For Codex:

```sh
curl -fsSL https://chatgpt.com/codex/install.sh | sh
exit
sudo -iu agents
codex login --device-auth
```

Both print a link to open in the browser on your own computer. Claude Code gives you a code to paste back; Codex shows one to type there.

Then sign in to GitHub, so a play can push its branch. Nexul gives it no write access of its own:

```sh
gh auth login --hostname github.com --git-protocol https --web
gh auth setup-git
exit
```

This also shows a code to type in your own browser. Use a GitHub account that can write only to the repositories the server works on. Your own account opens every repository you can.

### 3. Pair it

1. In Nexul on your own computer, open **Computers** from the **Agent** page and press **Add a computer**. Copy the command under **macOS / Linux**.
2. Run it on the server **from your own account**, with one change: `sudo sh` becomes `sudo env SUDO_USER=agents sh`. That installs everything for `agents`, not for you.

   ```sh
   curl -fsSL https://nexul.io/computer.sh | sudo env SUDO_USER=agents sh -s -- <token>
   ```

3. Watch **Computer connected**, **T3 Code found** and **Paired** turn green. There is no link to open on the server.
4. Press **Set up**, then **Set up all**. Switch off an agent you didn't install. See [Set up a computer](/docs/guide/computer-setup/).

The command installs two services, and both start at boot with nobody logged in: `nexul-computer`, the Nexul app, and T3 Code as a background service of `agents`. Both run as `agents`. To see it for yourself, run `sudo reboot` and wait for the server to read **Online** and **T3 Code answering** in Computers.

If you add an agent later, T3 Code doesn't see it until it restarts. Run `t3 service restart` as `agents`, then **Restart Nexul app** in the server's **…** menu.

### 4. Give it work

1. In Computers, open your project under **Where runs go** and press **Add** beside the server, which clones the repository there. If the project isn't listed, [create it](/docs/guide/projects-and-repositories/#creating-a-project) first.
2. Open the server's page and, under **Labels**, add one such as `night`. While you are there, press **Use my GitHub identity** if **Git identity** reads **Not set**.
3. On the **Agent** page, open an [auto play](/docs/guide/auto-plays/) or add one. Set **Runs as** to you and **On computers** to **Labelled** `night`. For a nightly round, pick [**On a schedule**](/docs/guide/auto-plays/#on-a-schedule) under **When**.
4. Press **Test** in its editor to see which tickets it would take and on which computer. Then switch it on.
5. Set [limits](/docs/guide/auto-plays/#limits-on-automatic-runs) before the first night. They start off.

Without the label, a run goes to the first computer in [your order](/docs/guide/paired-computers/#your-computers-in-order) that can take it. Put the server last to use it only when your laptop can't. Runs you press yourself follow that order and ignore the auto play's rule.

**Runs at once** starts at 1. Raise it, up to 5, once you know what one run takes, and set **Threads start in** to **New worktree per thread** so two runs never edit the same files.

To stop a heavy run from taking the whole server down, cap what `agents` may use, here at 12 GB. The cap covers T3 Code and every agent together, and past it Linux ends one of their processes:

```sh
sudo systemctl set-property user-$(id -u agents).slice MemoryMax=12G
```

## When it is off or signed out

| What happened | What a run does |
|---|---|
| The server is off, or T3 Code isn't answering | An automatic run waits and starts once it is back, or goes to your next computer if its rule allows one. |
| It goes away during a run | Nexul keeps trying for 15 minutes, then the run fails. |
| The agent is signed out | The run starts and fails. The server's page reads **Signed out** under **Provider CLIs**. Sign in again as `agents`. |
| The agent's account has used up its limit | The run fails, unless **Skip when out of usage** is on, which waits for the reset or uses your next computer. |
| GitHub is signed out | The agent works but can't push. The page reads **Not signed in** beside **GitHub**. |

A failed run tells you in your Inbox.

## Share it or not

Unshared, only you use the server. A teammate's own auto plays never land on it. One that **runs as** you does, whoever's ticket sets it off, and acts as you.

To let teammates use it, open **Share…** in its **…** menu and [allow each person](/docs/guide/paired-computers/#share-a-computer) what they need:

| Permission | What they can do on the server |
|---|---|
| **See this computer** | See whether it is online. |
| **Run agents** | Run their plays there. They press **Add to your order** first, for auto plays to reach it. The run acts in Nexul as them, but uses your agent's account and the server's GitHub sign-in. |
| **Run commands** | Open a shell as `agents`. |
| **Read logs** | Read the Nexul app's log, and those of any containers `agents` can see. |

**Run agents and Run commands both reach everything on the server**, your sign-ins included, because every run is the same `agents` user. Share it only with people you would hand those to.

## What a run can reach

Anything `agents` can, whichever project the run is for:

- **Every checkout on the server**, not only its own project's.
- **The sign-ins in its home folder**: the agent's account, GitHub, and your Nexul token, which setup writes in plain text to the agent's settings. That token can do in Nexul what you can.
- **The network**: the internet, every machine the server can reach on a private network, and services on the server itself. At a cloud provider that includes the address that hands out the machine's own cloud credentials.
- **Docker**, if you gave it access. That is the same as root.
- **Other files on the server** that any user may read. Not another user's home folder on current Ubuntu, and not root's files.

### Limit it

Nothing here turns the server into a sandbox. Each item takes something out of reach:

- **Keep secrets off it.** No production keys, no SSH key to other servers, no cloud role on the machine. This does more than the rest together.
- **Limit GitHub.** Use an account with only the repositories it needs, and protect the main branch so that a person has to merge.
- **Limit the Nexul token.** In **Settings → Security**, hold the server's token, "Nexul MCP on …", to [the projects it works on](/docs/guide/api-and-tokens/), or tick tools it must [ask you about first](/docs/guide/mcp-server/#ask-before-a-risky-call). Both cost something at night. Changes made with a token held to projects start no auto play, so a ticket it moves to Testing doesn't wake Test with AI. A call that asks first fails after 30 minutes with no answer.
- **Limit the network** with your provider's firewall, or a network of its own with no way to your other machines. It has to reach Nexul, GitHub, the agent's provider and wherever your packages come from.
- **Turn off the terminal.** The **Terminal** switch on the server's page stops commands sent from Nexul. To turn them off on the server itself, where Nexul can't turn them back on:

  ```sh
  sudo env SUDO_USER=agents ~agents/.local/bin/nexul shell off
  ```

  Agents still have a shell in their runs.
- **Use a second server** for projects that must not see each other. A second user on the same server doesn't work: one server pairs as one computer.

Text a stranger wrote, such as an issue or a web page the agent reads, can try to steer it. Auto plays skip [tickets a stranger wrote](/docs/guide/auto-plays/#what-never-starts-one), but nothing filters what an agent opens during a run.

## Keep it up to date

- **The Nexul app** updates itself when your Nexul is upgraded.
- **T3 Code**: run `t3 update` as `agents` while no run is going, since it restarts T3 Code.
- **The agent**: run `claude update`, or Codex's install command again, as `agents`.
- **The system**: update and restart it like any server. Runs that wait start once it is back.
- **Disk**: `du -sh ~/.t3/worktrees`, as `agents`, shows what old runs left. **Free disk** on the server's page shows what is left.

## Take it away

1. Press **Remove** in the server's **…** menu. Nexul ends its sessions there, revokes the server's token, and the Nexul app deletes itself. If the server is off, that happens when it next comes online.
2. T3 Code, the checkouts and the sign-ins are still there. Push any work you want to keep, then delete the user with everything in its home folder:

   ```sh
   sudo loginctl disable-linger agents
   sudo loginctl terminate-user agents
   sudo userdel --remove agents
   ```

3. End the server's sessions in your GitHub and agent accounts as well. Deleting the files doesn't sign them out.
