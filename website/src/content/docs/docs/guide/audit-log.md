---
title: Audit log
description: What the audit log records, how to check nobody changed it, how to keep it up to three years, and how to stream each change, signed, to your own log store.
sidebar:
  order: 4
---

The **audit log** is the instance's record of changes: one row each time someone, or an agent acting for them, changes something. Every instance keeps it 45 days and serves it at `GET /api/audit` to whoever holds **Read audit log**. With an [enterprise license](/docs/guide/enterprise-license/) key that includes **Audit log**, you can keep it longer and send each row to your own log store as it is written.

## What is recorded

One row per change:

- each request through the API that changes something, from the browser, an integration, an automation or a script;
- each call an agent makes over [MCP](/docs/guide/mcp-server/) to a tool that changes something;
- each message a [bot](/docs/guide/bots/) posts.

A row names who made the change (a person, an integration, an automation, a deployed stack or a bot), the token it came with, the action (`PATCH /api/tickets/…` or `mcp ticket_update`) and when. It holds no request body.

It also says how the change came in, as `via`:

| `via` | The change came from |
| --- | --- |
| `session` | someone signed in, in the browser or the phone app |
| `token` | a personal access token, from a script or an agent |
| `computer` | whatever holds a [paired computer](/docs/guide/paired-computers/)'s token, with `via_computer_id`: your own agent there, or a play run with every tool on an agent other than Claude. The row does not say which |
| `run` | an agent run with a token of its own, with `via_computer_id` and, for a [play](/docs/guide/plays/) run, `via_trail_id` |
| `grant` | an MCP client someone signed in to Nexul |
| `automation`, `integration` | an automation or an integration's token |
| `stack` | a deployed stack's [own token](/docs/guide/api-and-tokens/#a-token-for-an-app-you-deploy) |
| `webhook` | a bot's post |
| `server` | `nexul server owner-link`, run on the server's own machine, with the Owner the link is for in the action. The row can't say who ran it |
| `owner_link` | someone who signed in as an Owner with such a link |

Nexul reads `via` from the credential, never from anything the caller sends, so an agent cannot claim to be a different run. A play run on Claude has a token of its own, except for what it does after Nexul restarted while the computer was away and found the run again later; those rows say `computer`. On another agent it has one when it runs on someone else's computer, is held to fewer Nexul tools, or was set off by a call that waited for approval; otherwise it uses your computer's token, so its rows say `computer`. Look a run up by its trail id with `trail_list`.

Rows written before Nexul recorded `via` have none, which means not recorded.

Not recorded: reads (opening a page, listing tickets, a `_get` tool), and what people do on their own computers, which is [computer activity](/docs/guide/paired-computers/) and has its own permission.

## Check nobody changed it

Each row written since this version is a link in a hash chain: its hash covers its own fields and the hash of the row before it. Editing or deleting a row breaks every link after it, and the check names the first row that no longer follows.

In **Settings → Instance → Audit hash chain**:

- **Check chain** walks the chain and shows **Intact** with the number of rows, or **Broken at #N** with the row and what went wrong: it or the row before it was *changed*, or rows before it are *missing*. Under **Intact** it shows the head, the last row's place and hash as `seq:hash`.
- **Export proof** downloads `audit-proof.zip`: every chained row in `audit-chain.jsonl` and `verify.py`, which checks them on any computer with Python 3 and nothing else installed:

  ```sh
  python3 verify.py audit-chain.jsonl
  ```

  It prints `OK` with the head, or `BROKEN` with the first row that does not match, and exits 1.

Both need **Read audit log**. Over HTTP, `GET /api/audit/verify` checks up to 1,000 rows a call; pass its `next` as `?after=` to go on. `GET /api/audit/proof` returns the zip.

Rows written before this version are not chained. The check counts them, and the chain starts after them.

On the [phone app](/docs/guide/phone-app/), **Audit log**, under **All** in the menu, has the same **Check chain**, for whoever may read the audit log, with **Copy head** under **Intact**. **Export proof** is a file for a computer, so it stays on the web.

### Checkpoint it outside Nexul

The chain lives in the same database as the rows. It catches a change someone makes to a row without recomputing every hash after it. It does not stop someone who can write the whole database file: they can recompute the chain from their change on, or delete the newest rows. It is tamper-evident, not tamper-proof.

What catches that is a copy kept outside the instance:

1. Click **Check chain** and copy the head (`seq:hash`) somewhere the instance cannot write: a ticket in another system, a signed email, a note in your password manager. Do it on a schedule, for example monthly.
2. Later, export the proof and check the copied head is still on the chain:

   ```sh
   python3 verify.py audit-chain.jsonl --expect 1234:9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08
   ```

   It fails if that row's hash changed, or if the chain now ends before it.

With the stream on (below), each delivered row carries `chain_seq` and `chain_hash`, so your log store keeps every hash outside Nexul as it is written.

### Old rows and the chain

Deleting rows past the days kept does not break the chain. Nexul deletes from the chain's start, in order, and keeps the last deleted row's place and hash as a checkpoint; the chain is checked from there, and the check says so. The checkpoint is in the same database, so an Owner's pruning and someone with full write access moving the checkpoint look alike. A head you copied before it was pruned reads as pruned, not as changed.

## Keep it longer

In **Settings → Instance → Audit log**, set **Days kept** to any whole number from 45 to 1,095 and click **Save**. Each day the rows older than that are deleted. The published events and deploy logs Nexul keeps for itself stay at 45 days.

If the key lapses, the days you saved still hold: nothing the longer setting was keeping is deleted. To go back to 45 days, click **Remove settings**, which works with or without a key. The next daily pass then deletes the older rows.

## Stream it

Each row can be posted to one HTTPS address as it is written: Splunk's HTTP event collector, Datadog, Elastic, a Loki gateway or your own function.

1. Enter the **Destination**, an `https://` address. `http://` works only for `localhost`, for trying a receiver out.
2. Leave **Signing secret** blank to have one made, or paste your own. A [secret reference](/docs/guide/external-secrets/) such as `op://vault/item/field` is read from your secrets manager.
3. Click **Send a test**. One signed sample row goes to the destination, and the card shows what it answered. Nothing is saved or queued.
4. Turn on **Send each change** and click **Save**. A secret that Nexul made shows once under the field. Copy it into your receiver now.

Only rows written while the stream is on are sent. Rows written before you turned it on are not.

### What arrives

One `POST` per row, with `Content-Type: application/json`:

```json
{
  "delivery_id": "01a214cc-9f0e-7c4b-a1d2-5e3f60718293",
  "id": "01a214cc-45ad-79d3-852a-16fb42261530",
  "created_at": "2026-11-14T09:30:00Z",
  "actor_type": "user",
  "actor_id": "01a214cb-84a2-7026-b70a-12dc1b02b9a2",
  "token_id": "",
  "action": "PATCH /api/projects/abc",
  "instance_url": "https://nexul.example.com",
  "via": "run",
  "via_computer_id": "01a214cb-2c11-7a40-9e1f-0b8d3a6c5e77",
  "via_trail_id": "01a214cc-07b9-7d22-b3e4-6a1f2c9d8e01",
  "chain_seq": 1234,
  "chain_hash": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
}
```

`via`, `via_computer_id` and `via_trail_id` are empty when not recorded. `chain_seq` and `chain_hash` are the row's place and hash on the [chain](#check-nobody-changed-it), 0 and empty for a row from before it. Fields are only ever added to this body, never renamed or removed, so ignore any you do not know.

`X-Nexul-Signature` carries `sha256=` and the hex HMAC-SHA256 of the raw body under the signing secret, the same header [integrations](/docs/guide/api-and-tokens/) receive. Check it before you trust the body:

```js
import { createHmac, timingSafeEqual } from "node:crypto";

const expected = Buffer.from("sha256=" + createHmac("sha256", secret).update(rawBody).digest("hex"));
const given = Buffer.from(request.headers["x-nexul-signature"] ?? "");
const valid = given.length === expected.length && timingSafeEqual(given, expected);
```

### Retries and duplicates

A delivery counts as delivered only when the receiver answers with a 2xx. A redirect is not followed. The receiver may be on your own network or the server itself, but never on a link-local address such as a cloud's metadata service; a refused address fails at once, with the rule named and no retry. Any other answer, or none within 15 seconds, is retried after 1, 2, 4, 8 and 16 seconds, then every 30. After 8 attempts the row stops and shows under **Deliveries** as failed, with the reason. Fix the receiver, then click **Retry failed** to send those rows again.

Delivery is at least once. A row can arrive twice, for example if the server restarts between your 2xx and recording it. A retry can also arrive after newer rows. Dedupe on `id`, which is the same on every attempt, and order by `created_at`. `delivery_id` is new on each attempt.

Rows wait in a queue as long as the log keeps them. A receiver that is down for a day misses nothing: the rows queue up, and the card shows how many are waiting and when the last one went out. Turning the stream off keeps what is queued, and it is sent when you turn the stream back on. While the key is lapsed, nothing new is queued and nothing is sent.

**Rotate secret** makes a new signing secret and shows it once. Deliveries carry the new signature from then on.

## From an agent

`instance_get` returns the audit log settings with the rest of the instance's state: the days kept, the destination, whether the stream is on, and the waiting and failed counts. It never returns the secret. `instance_update` with an `audit` object takes `retry_failed`, which sends the failed rows again, and `remove`, which deletes the settings. The days kept, the destination, its secret and the switch are changed only in the web app, signed in as yourself: an agent and a token are refused. Reading the log itself is `GET /api/audit`, and checking it `GET /api/audit/verify` and `GET /api/audit/proof`.
