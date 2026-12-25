---
title: Watch a stack
description: Read a stack's logs, requests, CPU and memory, get told when errors climb, and check its sites and nightly jobs from outside.
sidebar:
  order: 6
---

This page is about seeing how a [stack](/docs/guide/stacks-and-deploys/) is doing and setting what should raise an alarm. For what happens once something is down, see [Outages and on call](/docs/guide/outages/).

A crash, and a container that [runs but is unhealthy](#unhealthy-containers), are noticed without any setup. The error-rate rule and checks below are off until you turn them on, under the stack's **Settings → Alerts**, which takes `stacks:write`.

## Logs

The stack's **Logs** tab shows what each container prints: the last lines, then new ones as they arrive. Pick the service at the head of the toolbar, switch between **All** and **Errors**, or pause to stop following. Values from the stack's environment are masked before they reach your browser. Reading container logs takes `stacks:logs`.

When the stack's runner is offline, the view says so and keeps retrying; **Details** shows the server's own message. Nexul's own logs are elsewhere; see [Logs](/docs/guide/logs/).

## Requests

A stack with a hostname shows a **Requests** card on its **Overview**: the last hour's total requests, the share that answered 5xx, and one bar for each minute, with the 5xx part in amber. Nexul keeps only these per-minute counts, for a day, and never a request itself.

It counts only while the [error-rate rule](#error-rate) is on. Where the counts come from depends on the gateway carrying the hostname:

- **Reverse proxy.** The gateway's Traefik counts requests per route, and the machine's runner reads them. A proxy gateway deployed by an old Nexul counts after its next redeploy.
- **Cloudflare tunnel.** Nexul asks Cloudflare's analytics once a minute, so the connected token needs **Zone → Analytics: Read** (see [token permissions](/docs/guide/topology-and-dns/#cloudflare-api-token-permissions)). The numbers arrive a couple of minutes late. Without that permission the stack just has no request data.

A minute nobody could count is a gap in the chart and never a zero. After five such minutes the card says `No request data since 10:42`. `stack_get` returns the same hour under `requests`, and `GET /api/stacks/{id}/requests` serves the card.

## Resources

The **Resources** card on a stack's **Overview** charts its services' CPU and memory over the last hour, **24h** or **7d**. Pick **All services** or one. A dashed tick marks each deploy, and hovering it names the ref and how it went. Someone who may not read the stack's deploys sees the charts without the ticks, and a line that says so.

CPU is in percent of one core, so a service busy on two cores shows 200%. Memory reads against the service's own limit; a container with no limit reports the machine's memory.

The machine's runner reads every container once a minute, with no switch. The hour view draws a reading a minute; the day and week views draw one per 15 minutes, each the busiest minute of the fifteen. Older readings are deleted. A machine reports at most its 64 biggest containers by memory, and containers on a Windows container host are not charted yet. If the card stays empty while a stack runs on Linux, report it with the runner's log.

Anyone who can open the stack sees the card. `GET /api/stacks/{id}/stats?hours=1..168` serves it, and `stack_get` with `stats_hours` returns each service's latest and peak CPU and memory.

## Unhealthy containers

A container can run and still not work. If its image or compose file has a Docker `healthcheck`, the machine's runner follows it. Once Docker has called the container unhealthy for two minutes in a row, its service on the stack's **Overview** reads **unhealthy**, with a line such as `Unhealthy since 10:42 · curl: (7) Failed to connect`, and **Health** names it in amber. The line ends with what the healthcheck last printed, cut to 500 characters, with values from the stack's environment masked. Reading that part takes `stacks:logs`.

It clears once the container has been healthy for a minute, or at once when it is stopped, crashes or is replaced. One that keeps going back and forth stays a single episode. Nothing opens while a deploy of the stack runs.

It isn't an outage: the stack's watchers get one notice when it starts and one when it is over, nobody is paged and no ticket opens. A crash's own notice takes the place of the second. The line opens [the episode's page](/docs/guide/outages/#the-episode-page). Agents find it in `stack_get` under `degraded`.

A container without a healthcheck is never unhealthy; watch it with a [check](#checks) from outside. A machine whose runner is older than this feature reports no health until the runner is updated.

## Error rate

A stack can watch its own 5xx answers. Under **Settings → Alerts**, find the **Error rate** card and turn on **Alert when 5xx errors stay high**.

By default it trips when more than **5%** of the requests in the last **5 minutes** answered 5xx, with at least **20** requests in those minutes, so one failed request at 3am wakes nobody. The three numbers are fields under the switch: the limit from 0.1% to 100%, the minutes from 1 to 60, the requests from 1 up. The rule counts all of the stack's hostnames together. Turn the switch off to stop it.

The switch is greyed out with its reason when it can't work: the stack has no hostname, or the Cloudflare token can't read analytics.

Tripping opens an **episode**: the stack's **Health** reads `5xx 7.2%` in amber with the time it began. It ends once every minute of the window has stayed at or under the limit, and Health reads `5xx recovered` for an hour. A window with a minute nobody could count neither trips the rule nor ends an episode. Switching the rule off ends an open episode without a recovery. [Who hears about it](/docs/guide/outages/#who-is-told) is the same as for a crash.

Agents set it with `stack_update` and its `error_rate` field (`enabled`, `percent`, `minutes`, `min_requests`). `stack_get` shows the rule as `error_rate`, why it can't work as `error_rate_unavailable`, and an open episode as `open_error_rate_episode`.

## Checks

A check watches a stack from outside it. Under **Settings → Alerts**, find the **Checks** card and choose **Add check**. A check needs a stack in a project and starts switched off. A workspace keeps at most 50.

### Is the site up, and its certificate valid

**Uptime and certificate** probes one of the stack's own hostnames over HTTPS from the Nexul server, every minute unless you space it out, up to once an hour. Pick the hostname and type a path such as `/health`. Any answer below 400 is up; a redirect counts and is not followed.

The same probe reads the certificate, and the stack's watchers and channel are told once when it comes within 21 days of expiring and once more within 7. The probe reaches public addresses only, so a hostname that resolves to a private address reads **Could not be reached**.

If the hostname stops routing to the stack, the check switches itself off and the watchers are told.

### Did the nightly job run

**Heartbeat** gives a job a URL to call each time it finishes, such as `curl -fsS -X POST <url>` at the end of a backup. Set how often it runs (a minute to a week) and how late it may be (up to a day, 5 minutes by default).

- The URL is shown once, when the check is added. **New ping URL** in the row's menu makes another and stops the old one counting. Only a person signed in to the web app gets one: an agent or a token can add an uptime check but not a heartbeat.
- Each address may ping once a second with a burst of 20. Behind a proxy or a tunnel, set `NEXUL_TRUSTED_PROXIES` to the proxy's addresses, or every job shares that burst.
- After the server restarts, an archived workspace is restored, or a heartbeat's timing is changed, the heartbeat gets a full period and grace before a ping counts as missed.

### When a check fails

Three failures in a row open an episode and two passes in a row close it, so a blip of a minute or two tells nobody. A heartbeat opens one at its first missed deadline and closes it at the next ping. [Who hears about it](/docs/guide/outages/#who-is-told) is the same as for a crash.

Each row shows the newest result (**Up · 200**, **Down · 503**, **Could not be reached**, **Pinged** or **No ping in time**) beside a strip of the last 30. Nothing else of an answer is kept. Switching a check off ends its episode without a recovery; removing it drops its results and leaves its ticket.

**When everything looks down at once**, it may be the Nexul server that can't reach the outside. So when more than half of the hostnames your uptime checks watch don't answer, at least three of them on at least two stacks, while the runners on their machines are connected, Nexul holds their alerts back and tells the instance Owners once. It also does so when the runners of all of several machines are gone at the same moment. The hold ends when most answer again, and after 10 minutes at the latest: whatever still doesn't answer then is reported, dated from when it began. The **Checks** card says when alerts are on hold.

Agents read the checks on `stack_get` as `checks`, with the hostnames a new one may probe as `check_hostnames`, and change them with `stack_update`'s `add_check`, `update_check` (`rotate_token` for a new ping URL) and `remove_check_id`. `checks_paused_since` says when alerts went on hold. The events are `stack.check_failed`, `stack.check_recovered`, `stack.check_certificate_expiring`, `stack.check_switched_off`, `instance.checks_paused` and `instance.checks_resumed`.

## When a machine's disk fills

A stack goes down with the machine under it. Each machine's disk and memory show on the **Runners** page, and its disk alert tells whoever manages the machine when the disk stays over 85%. See [Disk and memory](/docs/guide/runners/#disk-and-memory).
