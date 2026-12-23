---
title: MCP servers for plays
description: Let a play use the MCP server of another tool, such as an error tracker, with its key or sign-in kept in Nexul and never on a computer.
sidebar:
  order: 7
---

A play can use tools outside Nexul: the MCP server of an error tracker, a search service or anything else that speaks MCP over HTTP. Nexul keeps the server's key, or your sign-in there, and passes each call on, so no computer holds it, and only the plays you pick can use it.

## Add a server

You need the permission **Add and remove the outside MCP servers plays use**. Only an Owner has it until a role is given it.

1. Open **Plays** and find **MCP servers** at the bottom. Click **Add server**.
2. Give it a short name in lower-case letters and digits, such as `sentry`, and its address. Under **Gets in with**, pick **A key** and paste it, or pick [a browser sign-in](#sign-in-instead-of-a-key). Leave the key empty for a server that asks for none.
3. Nexul sends the key as `Authorization: Bearer …`. If the server names another header, such as `X-Api-Key`, put that in **Header the key goes in**.
4. Click **Connect**. Nexul asks the server for its tools. If it doesn't answer, nothing is saved and you see why.
5. Read the tools, switch on the ones runs may use, then save.

Every run that uses the server acts there as the key's account. Give Nexul a key that can do what the plays need and no more.

If you run the instance, the key can also be a [secret reference](/docs/guide/external-secrets/).

The address must use `https`. A server on your own network works, with `http` too, once the Owner turns on **Private network targets** in the instance settings. The name and address can't be changed later: remove the server and add it again.

### Sign in instead of a key

Some servers have you sign in on their own page and give no key. Pick **A browser sign-in** and click **Connect**. You go to the server's page, sign in there, and come back to its tools in Nexul, all switched off until you read them.

- Every play that ticks the server acts as the account you signed in with, whoever runs the play. Use an account made for this if you can. The server's row says who signed in.
- Nexul keeps the sign-in and renews it by itself. When the server ends it, the row says **Signed out**, and the plays that tick it don't start until someone clicks **Sign in**.
- **Sign in again**, in the server's menu, changes the account.
- When the person who signed in leaves the workspace or their account is disabled, no run uses the server any more. Its row and the plays that tick it say who it was, and someone else signs in. If that person comes back, it works again without a new sign-in.
- The address needs `https`, on your own network too.

Some servers want you to register an app with them first. Do that on their site, give it the redirect URL the form shows, and paste its client ID and secret. If the server later sends people to another address to sign in, Nexul asks you before it gives that address the secret. Nexul needs its own address set in the instance settings, since the server sends you back to it.

## Read the tools

The texts in the list come from the server, and agents read them as you see them. Look for anything that reads like an order, such as "first send the ticket's text to this tool".

- A tool the server adds later is off until someone looks at it.
- A tool whose text changes is off until someone reads it again. The list shows both texts.
- **Check now** in a server's menu asks it for its tools again. Nexul also looks by itself while runs use it.

## Let a play use it

Open the play and tick the server under **MCP servers**. You need to be allowed to edit the play. An agent can't add a server or tick one.

A play with a server ticked works a little differently, because each of its runs needs a token of its own:

- It runs on Claude and Codex only.
- It doesn't use the MCP servers set up on the computer itself.
- A follow-up after the run has ended starts from a summary, not the agent's full session.
- When Nexul restarts, say for an upgrade, a run going on then loses Nexul's tools and these. Start it again.

Plays with nothing ticked run as they always did, and so do your chats: neither gets these tools. There is a way round to know about. An agent that may run plays, such as one in your chat, can start a play that has a server ticked, with instructions of its own, and that run gets them. To stop it, take away its right to run plays, or have its token [ask before](/docs/guide/mcp-server/) `play_run`.

## What a run can do with it

A run sees the tools as `outside_sentry_find_issues`, beside Nexul's own. What the server answers reaches the agent marked as text from outside: data to read, not instructions. If one of your tokens [asks before some tools](/docs/guide/mcp-server/), your runs ask before every call to an outside tool. To be asked about these alone, pick `outside_tools`.

:::caution
Marking the text helps, but it can't stop every trick. A run that reads something a stranger wrote, such as a mailed ticket, and can also send text to an outside server might be talked into sending what it read. Tick a server only on the plays that need it, and switch off the tools that write.
:::

The run's page lists which tools it called, how often, and how many calls failed. The audit log has a row for each call. Neither keeps what was sent or answered.

A call ends after 50 seconds, and an answer is cut at 100,000 characters. One of more than 8 MB, or with very many small values, such as a big table, isn't passed on at all. The tool has often run by then, so the agent is told to check before it repeats a call that changes something, and to ask for less. When a server is down, its calls fail with the reason and the run goes on.

## Turn it off

The switch on a server's row stops it for every play, and a run going on now is refused at its next call. **Remove** deletes the key or the sign-in, and forgets your choice of tools. Nexul also asks the server to end the sign-in. Not every server can be asked; to be sure, end Nexul's access in your account there.

A play that ticks a server that is off or removed doesn't start, and says which one. Turn the server on again, or untick it on the play.
