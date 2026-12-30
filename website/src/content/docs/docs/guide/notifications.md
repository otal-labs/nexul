---
title: Notifications outside Nexul
description: Post failed deploys, services going down, error-rate trips and plays waiting on an answer to Slack, Discord or your own webhook.
sidebar:
  order: 8
---

Nobody keeps a Nexul tab open at night. A notification destination posts the moments that need a person to the place your team already reads: a Slack or Discord channel, or your own endpoint as a signed webhook.

It is the reverse of a [bot](/docs/guide/bots/), which lets an outside tool post into Nexul.

## Add a destination

1. Open **Configuration → Notifications** and press **Add destination**.
2. Name it, such as `#ops`, and pick its type:
   - **Slack**: an incoming webhook URL from a Slack app, `https://hooks.slack.com/services/…`. Any receiver that takes Slack's JSON works too.
   - **Discord**: a channel webhook URL, `https://discord.com/api/webhooks/…`.
   - **Signed webhook**: your own `https://` endpoint.

   Nexul posts to public internet addresses. A URL that points, directly or through its hostname, at a private network or the server itself is refused when Nexul connects, unless the Owner allows private-network targets in **Settings → Instance**, which counts for [git hosts](/docs/guide/git-hosts/) too. A cloud's metadata address is always refused. Saving such a URL is refused at once, with the rule named. A send is checked again when it connects, so a name that later points somewhere refused fails then; a refused send is not retried, and its error names the rule that refused it.
3. Paste the URL, tick the events it should get, and pick a project if it should hear about only one.
4. Press **Add destination**.

The events are:

| Event | Sent when | Example |
| --- | --- | --- |
| Deploy failed | A deploy of a stack ends failed | `Deploy failed on web` |
| Service down | A service's container crashes, or a [check](/docs/guide/stack-health/#checks) fails; see [outages](/docs/guide/outages/#watching-a-stack) | `api crashed on web: exit 137, out of memory` |
| Error rate over its rule | A stack's [error-rate rule](/docs/guide/stack-health/#error-rate) trips | `5xx at 12% on web over the last 5 minutes, above 5%` |
| Play waiting on an answer | A [play](/docs/guide/plays/) stops to ask a question | `Fix with AI is waiting on an answer` |

A container that [runs unhealthy](/docs/guide/stack-health/#unhealthy-containers) is not posted: only the stack's watchers hear of it, in their inbox.

Each message is that line and a link to the page in Nexul. It never carries logs, ticket or doc titles, or secrets, so a Slack channel shared with people outside a project learns only that something needs a look. Links need the instance's address, set in **Settings → Instance**; without one the message is the line alone.

A destination sends only what its owner can read: the person who last set its URL, events or project, shown on its row. It is checked when a message is queued and again just before it is sent. If they lose access to a stack or leave the workspace, its messages about that stack are skipped, and **Last sends** says so, until someone with access saves it again.

## Send test and the last sends

**Send test** in a destination's **…** menu posts `Test from Nexul: #ops is set up` straight away, whether the destination is on or off, and shows whether it arrived. Each row shows when it last sent, failed or skipped a message, with a green, red or amber dot. **Last sends** opens the newest 50 messages it sent, is still trying, gave up on or skipped, with the answer each one got. It leaves out messages about stacks, tickets or docs you can't open.

## When a send fails

Each destination has its own queue, sent in order, so one that is down never slows another or anything else in Nexul. A send that gets no answer within ten seconds, or any answer but a 2xx, is tried again after 30 seconds, then a minute, two and four: five tries in all, after which it is given up and shows as failed in **Last sends**. An event that arrives twice is still sent once.

A destination whose sends are given up **three times in a row** is switched off, the messages waiting behind them are skipped, and its owner gets an inbox notice. Fix the URL, send a test, and switch it back on. Turning a destination off yourself skips what it has queued, too. So does disabling or removing the account of its owner: everyone who may read the workspace's destinations gets an inbox notice, and it stays off, also once the account is active again, until someone switches it on. Someone else who does becomes its owner.

## Signed webhooks

A signed webhook gets a JSON body:

```json
{
  "event_id": "01a25d04-…",
  "event": "service_down",
  "title": "api crashed on web: exit 137, out of memory",
  "url": "https://nexul.example.com/acme/stacks/9f2c…",
  "workspace_id": "workspace-default",
  "subject_type": "stack",
  "subject_id": "9f2c…",
  "sent_at": "2026-12-10T08:00:00Z"
}
```

`event` is `deploy_failed`, `service_down`, `error_rate`, `play_waiting` or `test`. Every post carries `X-Nexul-Signature: sha256=<hex>`, the HMAC-SHA256 of the raw body under the destination's signing secret. Nexul makes the secret when you add the destination and shows it once: copy it then. **Rotate secret** in the row's **…** menu makes a new one, shown once, and the old one stops signing at once. Delivery is at least once, so dedupe on `event_id`, and reject a post whose `sent_at` is more than five minutes old, so a captured post can't be replayed later.

## Change, turn off or delete

The switch on a row turns a destination off and on. **Edit** changes its name, URL, events and project; a blank URL keeps the saved one. **Delete** removes it with its log of sends. The URL and the signing secret are stored encrypted and never shown again; the list shows only the URL's host.

## Who can do what

Reading the list and the log takes `destinations:read`; adding, changing, testing, rotating and deleting take `destinations:write`. Adding, changing and rotating must also be done signed in as yourself, never with a token. The Owner role holds both. Give them to other roles on the workspace's **Access** page.

## On the phone

**Notification destinations**, under **All** in the menu, lists the workspace's destinations for whoever holds `destinations:read`, each with its type, last send and switch. Tap one to see its host, its events and who it sends as, press **Send test**, and read its last 50 sends. The list follows changes made on the web as they happen. Adding, editing and deleting stay on the web.

## Over MCP

`notification_list` with `workspace_id` and `destinations: true` lists a workspace's destinations, each with its last send, and with `destination_id` that destination's last 50 sends. `workspace_update` takes `test_destination` or `remove_destination`, one per call. A URL is never returned. Where alerts go is a person's decision, so adding a destination and changing its URL, events, project or secret take your own signed-in session: `add_destination` and `update_destination` are refused for every agent, and the same routes refuse a personal access token.
