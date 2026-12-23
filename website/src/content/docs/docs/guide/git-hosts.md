---
title: Gitea and Forgejo
description: Connect your own git host beside GitHub, attach its repositories and deploy from them.
sidebar:
  order: 5
---

A workspace can connect a Gitea or a Forgejo of its own, beside the instance's [GitHub App](/docs/guide/github-app/). Its projects then attach repositories from either, and one project may use both.

## Connect a host

1. On the host, make an account for Nexul, such as `nexul-bot`, and make it an administrator of each repository you want to attach. Adding a webhook takes that.
2. Signed in as that account, create an access token with `read:user`, `write:repository` and `write:issue`.
3. Create a second token with `read:repository` alone, for builds. It's optional: without it, your machines clone with the first one.
4. In Nexul, open **Configuration → Git hosts**, press **Connect host**, and enter the address people sign in at and the tokens. Nexul calls the host with them before it stores anything, and says what is wrong if it can't.

Connecting takes `git_hosts:write`, which only an Owner holds until a role is given it, and your own browser session: a token or an agent can't. The tokens are stored encrypted and never shown again. Replace one from the row's menu under **Change tokens**; **Check now** calls the host with what is stored.

Everyone who can create projects in the workspace sees the repositories the account administers, whether or not they can open them on the host. Give the account only what the whole workspace may work with. Another workspace doesn't see the host; it connects the same address with a token of its own.

### A host on your own network

Nexul calls public addresses. For a host on a private network, or on the same machine, the instance's Owner first turns on **Settings → Instance → Private network targets**. A cloud's metadata address is refused either way.

The other direction has to work too: the host posts to your instance's address when someone pushes. Gitea and Forgejo refuse to post to a private network themselves until `ALLOWED_HOST_LIST` in the `[webhook]` part of their `app.ini` names your instance.

If the host's certificate comes from an authority of your own, paste that authority's certificate under **Certificate authority**. Your machines use it to clone as well. An `http` address works, but the token can be read on its way, so keep it to your own network. A path in the address is lowercase.

## Attach a repository

The project wizard's repository step, and **Add repo** in the project's **Settings → Repositories**, ask which git host to use once one is connected. From there it's the same as GitHub: Nexul reads the repository for a compose file or a Dockerfile, adds its webhook, and deploys it.

Such a repository shows with its host in its name, `acme@git.example.com/widgets`, so it's never mistaken for `acme/widgets` on GitHub. [Automations](/docs/guide/automations/) get that owner in `git.push` and the other `git.` events.

Whoever administers the repository on the host can read its webhook's secret there. When someone who could leaves, remove the repository from the project and add it again: the new webhook has a new secret, and the old one stops counting.

A host that is down or slow holds up nothing else. Nexul asks it again for about 50 minutes, and what it still can't read then waits under the failed events, where an admin replays it.

A machine's runner has to be newer than v0.3.124-beta. An older one is refused the deploy with the reason, and updates itself.

## What works

| | GitHub | Gitea and Forgejo |
| --- | --- | --- |
| Deploy on a push, branch copies, builds on another machine | Yes | Yes |
| `CODEOWNERS`, stacks compared with a file | Yes | Yes |
| Pull requests linked to tickets with their state, reviews and checks, and the auto plays they start | Yes | Yes |
| Diffs and line comments in Nexul | Yes | Yes |
| Checkouts on people's computers | Yes | Yes, with the computer's own git sign-in |
| Secret scans | Yes | No, their API gives no diff of a push |
| Docs mirror | Yes | No |
| Issues synced to tickets, importing issues, signing in to Nexul | Yes | No |

A pull request links to a ticket by its key, as on [GitHub](/docs/guide/docs-tickets-and-board/). One from a fork links only when its author may push to the repository, or once it's merged. A review that asks for changes starts its [auto play](/docs/guide/auto-plays/) under the same rule. Commit statuses show as checks. Gitea sends each one as it changes; Forgejo tells Nexul only when one of its own workflows ends, so another CI system's status shows when the pull request opens, takes a push or gets a review.

An agent works with these pull requests through Nexul's own tools and the git sign-in on its computer; GitHub's `gh` doesn't reach them.

### On people's computers

A run finds a checkout of such a repository on its person's computer as it finds one from GitHub, and **Clone** makes one. It clones with the git sign-in the computer has for that host: Nexul never hands the workspace's token to a person's computer. If git there has none, clone any repository from the host once in a terminal so git keeps it.

T3 Code names a checkout's host without its port. Two hosts on one hostname, told apart by port alone, look alike to it when both have the same repository; pick the checkout in the project's settings then.

## Disconnect

**Disconnect** in the row's menu forgets the tokens. The host's repositories stay attached, their stacks keep running, and nothing new deploys from them until you connect the same address again. A host that is away or refuses its token affects its own repositories only.
