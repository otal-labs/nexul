---
title: Using Nexul
description: Go from a fresh server to your first project, ticket, agent run and deploy, then find your way around everything else.
sidebar:
  label: Overview
  order: 0
---

Nexul runs on your own server and keeps your projects, docs, tickets, chat and deploys in one place. You use it in the browser, agents use it through its MCP server, and scripts use its HTTP API.

The first time, go through these in order:

1. [Install](/docs/guide/install/): one command on a Linux server, a Mac or a Windows PC.
2. [Setup wizard](/docs/guide/setup-wizard/): give the instance its domain, connect GitHub and sign in as the owner.
3. [Add your computer](/docs/guide/paired-computers/#add-a-computer): agents run there, not on Nexul's server. It can be [a server of its own](/docs/guide/agent-server/).
4. [Create a project](/docs/guide/projects-and-repositories/#creating-a-project) and pick its repository.
5. [Write a ticket](/docs/guide/docs-tickets-and-board/#tickets) that says what to build.
6. [Run a play on it](/docs/guide/plays/#your-first-run): an agent builds it and opens a pull request.
7. [Deploy it](/docs/guide/stacks-and-deploys/#your-first-deploy), then [its branches](/docs/guide/branch-deploys/).

You can skip 3 and 6 if you only want to deploy, and 7 if you only want agents.

Before others rely on it, read [Backups](/docs/guide/backups/) and [People and access](/docs/guide/people-and-access/). [Upgrade](/docs/guide/upgrade/), [Logs](/docs/guide/logs/) and [Topology and DNS](/docs/guide/topology-and-dns/) can wait until you need them. [API and tokens](/docs/guide/api-and-tokens/) and the [desktop app](/docs/guide/desktop-app/) are for when you connect something else to the instance.

## Getting around

Press ⌘K on a Mac, or Ctrl+K anywhere else, to open the command palette; the Search row at the top of the sidebar opens it too. Type to jump to any page, board, settings section or tab (Tokens, Team or Roles, say), search the workspace for tickets, docs, pull requests, stacks, automations, channels, memories, meetings and releases you can open, start a new ticket, doc, channel or direct message, switch workspace, or change the theme. Results come as one list: up to three pages or actions whose name starts with what you typed, then what the search found, kind by kind and best match first (a name equal to what you typed, then one holding each word, then the most recently updated), then the other pages and actions that match. Each result says what it is under its title: a ticket's key and status, a pull request's number, or Doc, Stack, Memory and so on. Chinese, Japanese and Korean are found by any part of what is written, such as 超时 in 登录超时问题. Tickets and docs that mention your words only in their text sit under **In text**, those only close in what they mean come last while [search by meaning](/docs/guide/search-by-meaning/) is on, and a pull request opens the ticket it is linked to. When nothing matches, Enter starts a new ticket with what you typed as its title. Empty, it lists what changed lately in your current project, then every page, the boards and the create actions. Arrow keys move, Enter opens, Escape closes.

A workspace opens on your own work in the project the sidebar shows: **Your tickets** lists the open tickets waiting on you (yours to build, or to test once they reach testing), work in progress first; **Recently edited docs** lists the six docs edited last that you can open, newest first, with how long ago under a week and the date after that; **Inbox** holds your unread inbox rows first, then the latest read ones, and opening one reads it as the inbox does; **Plays running** lists the tickets a play is working on, the ones waiting for an answer first. Each section links to the board, the docs or the inbox for the rest. Without permission to read docs, the docs section is left out. **Shipped this week** lists the tickets finished and the deploys that ended in the last seven days (see [What shipped](/docs/guide/what-shipped/)). Agents read the same list with `next_move` on `ticket_list` (a login, or `me`).

The workspace switcher at the top of the sidebar lists every workspace you belong to. Beside each name, a spinner and a number count the plays running there that you can see, and a grey number counts its unread inbox rows.

Settings live in three places, and this guide names them the way the app does:

- **Settings**, the gear at the bottom of the sidebar, is yours: profile, appearance, notifications, security, booking page and computers. Below those, **Instance settings** shows the sections your role may open, such as **Instance**, **Team**, **Connectors** and **DNS**.
- **Configuration**, in the sidebar, is the workspace's: its name, notification destinations, import and export, and templates.
- A project's or a stack's own **Settings** is on that project or stack.

**Settings → Appearance** shows each mode and theme as a small picture of the app in its colours; picking one applies it at once, in this browser.
