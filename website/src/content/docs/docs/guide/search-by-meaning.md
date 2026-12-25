---
title: Search by meaning
description: Let search find tickets and docs by what they say, through an embedding model you choose, and see exactly what is sent where.
sidebar:
  order: 11
---

Search finds the words you type, up to the first 32 different ones. With **search by meaning** on, it also finds tickets and docs that say the same in other words: "sign in without a password" finds a ticket about passkeys. It is off until the instance Owner sets an address.

## What is sent, when and where

Nexul has no model of its own. It sends text to **one address the Owner enters**, and to nowhere else:

| What | When |
| --- | --- |
| The title and the first 24,000 characters of every ticket and doc, in every workspace | Once after you save the address, then about 30 seconds after each edit |
| What people type into search, and what their agents search for with `ticket_list`, `doc_list` and `mention_search` | As they search |

Secrets Nexul recognises, such as an access token pasted into a ticket, are masked before anything is sent. Chat, notes, files and memories are not sent, nor is a doc that is archived or in the trash. With a service on your own server, the text stays there. With a paid one, its provider receives it, so read their terms first.

## Turn it on

You need an embedding model behind an address that speaks the OpenAI format. With [Ollama](https://ollama.com) on the same machine, that is `ollama pull nomic-embed-text` and nothing more.

In **Settings → Instance → Search by meaning**, signed in as the Owner in the web app, click **Set an address**:

1. **Address** is the service's URL up to its version, such as `http://localhost:11434/v1`. It may be on this machine or your own network. An address on the internet needs `https://`.
2. **Model** is the model's name as the service knows it, such as `nomic-embed-text`.
3. **Key** is for a service that asks for one. It is stored sealed and never shown again; a [secret reference](/docs/guide/external-secrets/) works too. Change the address and you enter the key again.
4. **Test** sends one word and says whether a vector came back. **Save** appears once it did.

**Indexed** then counts up. The first round is paced so it leaves your service room for searches; each ticket or doc is found by meaning as soon as its turn has come, and by its words all along.

## What you see

In the command palette and the phone's search, word matches come first, as before. Up to five tickets and five docs that are only close in meaning follow. The same goes for an agent's `ticket_list` and `doc_list`, with up to ten: each is marked `by_meaning`, and `total` counts word matches only.

Everyone finds only what they can open. A project, ticket or doc you can't open adds nothing to your results or their count, and a token held to projects finds only theirs.

## When the address is slow or away

Search keeps answering by words, and the card says **Not answering** with the reason. The web app shows the word matches as fast as with this off. The phone and agents ask for everything at once, so while the address is slow a first search there can take up to a second longer. Nexul tries again by itself, at most five minutes apart.

If the card says some texts were **refused by the address**, the service would not take them, or the model made nothing of them. They are found by their words, and are sent again when they change or when you save the address again.

## Change or turn it off

- **Another model or address** deletes the index at once and sends everything again. Vectors of two models are never compared; until the new index fills, search finds words.
- **Turn off** deletes the address, its key and the whole index.

## Limits

The index holds 50,000 pieces of text of about 1,500 characters, some 25,000 tickets and docs. Past that the card says **Full**, and the rest are found by their words.
