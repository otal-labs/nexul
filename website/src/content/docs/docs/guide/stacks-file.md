---
title: Stacks in a file
description: Write a project's stacks and hostnames down in a file in its repository, compare every push with Nexul, and apply the differences yourself.
sidebar:
  order: 6
---

A project's [stacks](/docs/guide/stacks-and-deploys/) can be written down in a YAML file in one of its repositories, so changing them is a reviewed diff. Nexul compares the file with what it has and shows the differences. Nothing changes until a person presses **Apply**.

## Turn it on

Open **Project settings → Services → Stacks file**. It is off until someone switches it on.

1. Press **Copy as a file** and commit what you get, as `nexul.yml` for example.
2. Pick the repository and the file, then switch on **Compare on push**. This takes `stacks:write` in the project and your own sign-in; a token can't do it.
3. Press **Show differences** to see what the file would change: each value in Nexul beside the one in the file. **Apply** makes those changes.

```yaml
version: 1
stacks:
  - name: shop
    machine: m1
    strategy: compose
    repository: acme/shop
    branch: main
    compose_path: compose.yml
    env:
      - DATABASE_URL
    hostnames:
      - hostname: shop.example.com
        service: web
        port: 3000
```

To stop, switch **Compare on push** off. To undo a change you applied, revert the commit and apply again.

It also stops by itself when the person who switched it on may no longer change the project's stacks. The card says so, and someone who may can switch it on again.

## What applying does

- **A push only compares.** After a push to the default branch, the card says how many differences there are. Other branches and forks are not read.
- **Applying is your own act.** It does only what you may do by hand. If the file or a stack changed since you looked, it is refused and you see the new differences. One change that can't be made holds back all of them, with its reason.
- **An applied change is used by the stack's next deploy**, which a push starts if the stack has a [branch rule](/docs/guide/branch-deploys/) for it. Applying deploys none of your stacks. A new hostname works at once.
- **A hostname on a machine with no gateway deploys one first**, Traefik or cloudflared, as adding it by hand does. The plan says which, and on which machine.
- **A hostname something answers at already is refused**: another stack's, a tunnel's own, or a route or DNS record made at Cloudflare. If Cloudflare can't be asked, it is refused too. One that only a wildcard such as `*.example.com` answers moves to your stack, and the plan says so.
- **Nothing is removed.** What Nexul has and the file does not is listed under **Not in the file, kept**. Delete it yourself if you mean to.

## What the file holds

- **A stack is found by its name on its machine.** A renamed stack is also found by its first name, unless the file lists its new one.
- **A key you leave out keeps what Nexul has.** `dockerfile` and, for a run stack, `ports` can be set too.
- **`env` holds names only.** Set the values in the app. A file with a value or a secret in it is refused, with the line.
- **A file with a mistake changes nothing.** The card names the line.
- **Copy as a file leaves out what a file can't hold**, such as a wildcard hostname or a compose file outside the repository, and names it in a comment at the top. It stays as it is in Nexul.
- **Some things stay in the app:** mounts, commands, Docker networks, branch deploy rules, how a repository [without a Dockerfile](/docs/guide/creating-stacks/#without-a-dockerfile) is built, moving a hostname to another service, creating a run stack, and stacks made from a template.

Agents use the `stack_sync` MCP tool: it returns the plan, `apply` with the plan's digest applies it, and `export` returns the file.
