---
title: Using Nexul
description: Go from a fresh server to a deployed stack, then find your way around everything else.
sidebar:
  label: Overview
  order: 0
---

Nexul runs on your own server and keeps your projects, docs, tickets, chat and deploys in one place. You use it in the browser, agents use it through its MCP server, and scripts use its HTTP API.

The first time, read these in order:

1. [Install](/docs/guide/install/): one command on a Linux server, a Mac or a Windows PC.
2. [Setup wizard](/docs/guide/setup-wizard/): give the instance its domain and sign in as the owner.
3. [GitHub App](/docs/guide/github-app/): create the App Nexul signs people in and reads repositories with.
4. [Runners](/docs/guide/runners/): add the services that build and deploy.
5. [Stacks and deploys](/docs/guide/stacks-and-deploys/): ship a repository, then [its branches](/docs/guide/branch-deploys/).
6. [Topology and DNS](/docs/guide/topology-and-dns/): put your services on the internet.
7. [Logs](/docs/guide/logs/): read the instance's own logs.

Keep [Upgrade](/docs/guide/upgrade/) for later. The rest of the guide covers projects, docs and tickets, chat, agents and automations. [API and tokens](/docs/guide/api-and-tokens/) and the [desktop app](/docs/guide/desktop-app/) are for when you connect something else to the instance.

## Getting around

Press ⌘K on a Mac, or Ctrl+K anywhere else, to open the command palette; the Search row at the top of the sidebar opens it too. Type to jump to any page, board, settings section or tab (Tokens, Team or Roles, say), search the workspace for tickets, docs, pull requests, stacks, automations, channels, memories, meetings and releases you can open, start a new ticket, doc, channel or direct message, switch workspace, or change the theme. Results come as one list: up to three pages or actions whose name starts with what you typed, then what the search found, kind by kind and best match first (a name equal to what you typed, then one holding each word, then the most recently updated), then the other pages and actions that match. Each result says what it is under its title: a ticket's key and status, a pull request's number, or Doc, Stack, Memory and so on. Tickets and docs that mention your words only in their text sit under **In text**, and a pull request opens the ticket it is linked to. When nothing matches, Enter starts a new ticket with what you typed as its title. Empty, it lists what changed lately in your current project, then every page, the boards and the create actions. Arrow keys move, Enter opens, Escape closes.

A workspace opens on your own work in the project the sidebar shows: **Your tickets** lists the open tickets waiting on you (yours to build, or to test once they reach testing), work in progress first; **Recently edited docs** lists the six docs edited last that you can open, newest first, with how long ago under a week and the date after that; **Inbox** holds your unread inbox rows first, then the latest read ones, and opening one reads it as the inbox does; **Plays running** lists the tickets a play is working on, the ones waiting for an answer first. Each section links to the board, the docs or the inbox for the rest. Without permission to read docs, the docs section is left out. **Shipped this week** lists the tickets finished and the deploys that ended in the last seven days (see [What shipped](/docs/guide/what-shipped/)). Agents read the same list with `next_move` on `ticket_list` (a login, or `me`).

The workspace switcher at the top of the sidebar lists every workspace you belong to. Beside each name, a spinner and a number count the plays running there that you can see, and a grey number counts its unread inbox rows.

Settings live in three places, and this guide names them the way the app does:

- **Settings**, the gear at the bottom of the sidebar, is yours: profile, appearance, notifications, security, booking page and computers. Below those, **Instance settings** shows the sections your role may open, such as **Instance**, **Team**, **Connectors** and **DNS**.
- **Configuration**, in the sidebar, is the workspace's: its name, notification destinations, import and export, and templates.
- A project's or a stack's own **Settings** is on that project or stack.

**Settings → Appearance** shows each mode and theme as a small picture of the app in its colours; picking one applies it at once, in this browser.
