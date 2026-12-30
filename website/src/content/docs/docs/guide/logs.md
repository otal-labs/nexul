---
title: Logs
description: Read the instance's own logs through Nexul, from an agent or the API, or open the bundled OpenObserve yourself.
sidebar:
  order: 8
---

`nexul install` bundles [OpenObserve](https://openobserve.ai). Four sources write to it. Your stacks' container output is not here; read it on the stack's [Logs section](/docs/guide/stack-health/#logs).

## Where the lines come from

| `source` | What it is |
| --- | --- |
| `server` | Every line the server logs, with [a line for finished requests](#requests). |
| `web` | Errors and warnings from people's browsers, and a `main thread stalled for …ms` warning when a tab freezes for 2 seconds or more, sent once it recovers and naming the scripts that ran during the freeze. A tab the browser kills, after **Exit page** on a frozen tab or when it runs out of memory, logs `browser tab crashed (unresponsive)` or `(oom)` with the JavaScript call stack it was stuck in; Chrome sends these, and since it sends them without the person's sign-in, they name no user. |
| `runner` | The log of each runner that serves a [machine](/docs/guide/runners/), the one bundled with the instance included. |
| `automations` | The log of each [automations host](/docs/guide/automations/), the one bundled with the instance included. A script's own output is not here; it stays with the automation's runs. |

A doc or ticket editor that something else keeps rewriting, such as a browser extension restyling the page, would redraw what it rewrote forever and freeze the tab. The editor notices the loop, pauses for a moment so the tab stays usable, and logs one `doc editor mutation loop` error from `web`: its `mutation_1` to `mutation_5` name the changes that kept repeating, and `html_attrs` lists the attributes on the page's root element, where such extensions leave their mark.

A runner or host sends its lines to the server over the connection it already holds, and the server writes them to OpenObserve. Nothing needs to reach OpenObserve from another machine, and no OpenObserve login leaves the server. Each line is stamped by the server with the `source`, the runner's or host's `name`, its `machine` and its `version`, taken from the credential it connected with, so a line cannot claim to come from somewhere else: an attribute with one of those names is dropped. Lines go out every 2 seconds with tokens redacted, a runner's at its configured log level (`info` by default). A runner's or host's own journal keeps them too.

While the server is unreachable a runner or host keeps its newest 1000 lines and sends them when it connects again, so the line saying why the connection dropped is there. If more than 1000 pile up, the oldest go and the next batch carries one `dropped N log lines` warning. Restarting the runner or host loses what was still queued; its journal still has it.

A [paired computer](/docs/guide/paired-computers/)'s runner never sends its lines. They stay on that computer, and its owner, or anyone its share gives **Read logs**, reads them through Nexul instead.

## Requests

The server writes an `http request` line when a request ends, so you can see which routes are slow. A request that takes a second or more always gets one, and so does one refused with a 4xx status. Of the quick ones that went well, one in ten does.

| Field | What it says |
| --- | --- |
| `route` | The method and the route's pattern, such as `GET /api/tickets/{id}`, never the address that was asked for. A request refused before Nexul knew the route, such as one with no sign-in, shows the start of it: `GET /api/`. |
| `status` | The HTTP status of the answer, or `499` when the client left before there was one. |
| `duration` | How long it took, in nanoseconds: `1000000000` is one second. A tool call's line has the same field. It includes the time a client takes to send a file or download one. |
| `sample_rate` | How many requests the line stands for: `10` on a quick one, `1` on the others. |
| `suppressed` | How many lines like it were left out since the last one. At most 5 refused, 5 quick and 100 slow requests are written each second, so a flood can't fill the disk. |
| `request_id` | The id the answer carried in its `X-Request-Id` header. |

To count requests, add up `sample_rate` × (1 + `suppressed`).

A request that fails with a 5xx status has an `http request failed` line instead, with the same `route`, its `duration` and the cause, and is never sampled. When Nexul's own code crashed, the line is `http handler panicked`, with the stack. On a signed-in API route either one also has a `path`, the address that was asked for with tokens hidden, so you can find the ticket or doc that failed. No other line has one, because the address can be the credential, as a doc's share link, a bot's webhook, a heartbeat and a calendar feed are. Live connections, such as the page's own socket or a terminal, get no line, because they last as long as someone keeps them open. Neither do `/readyz`, `/openobserve/` and the web app's files, unless they fail. No line says who made the request or from where, but for a `request body cut` warning: a client that stops sending in the middle of a request is cut off after 30 seconds, and the line has its address, the route and how many bytes arrived.

## Reading the logs through Nexul

Call `instance_get` with a `logs` object. Every field is optional:

| Field | What it does |
| --- | --- |
| `source` | Only `server`, `web`, `runner` or `automations`. All of them when left out. |
| `level` | The lowest level returned: `debug`, `info`, `warn` or `error`. Defaults to `info`. |
| `since`, `until` | The time range, as a duration back such as `30m` or `2d`, or a time such as `2026-09-25T10:00:00Z`. Defaults to the last hour, and can span at most 7 days. |
| `trace_id` | Only the lines of one request, from a `trace_id` another line carries. |
| `name` | Only the lines of the runner or automations host with this name. |
| `text` | Only lines whose message contains this text, ignoring case. It cannot hold a backslash. |
| `group` | `patterns` counts alike lines instead of listing them: [Patterns](#patterns-in-a-noisy-window). `outliers` ranks what sets failed or slow work apart: [Outliers](#what-sets-slow-or-failed-work-apart). |
| `slower_than` | With `outliers` only: compare what took at least this long, such as `500ms` or `2s`, instead of what failed. |
| `limit`, `offset` | 1 to 500 lines or patterns, 100 by default, and how many to skip. `outliers` takes neither. |

Lines come back newest first, in the same `items`, `total`, `has_more` and `next_offset` shape as every list. Each line has its `time`, `level`, `source`, `message` and `trace_id`. A runner's or host's lines add `name`, `machine` and `version`, a browser's add `user_id` and `url`, and every other field the line carries sits in `attrs`: the ids a server line logs and its error, under `exception_message` or `error`, are there.

The answer also carries the `until` it read up to. A first page pins `until` to now; pass it back with `next_offset` for the next page, so lines logged meanwhile do not shift the pages.

The same read is `GET /api/instance/logs`, with those fields as query strings, for the browser, an integration token with `logs:read`, or `curl`.

Before a line leaves the server, any field whose name holds `token`, `secret`, `password`, `key`, `auth`, `cookie`, `credential` or `env` is dropped, every token Nexul made (such as `dep_` or `ses_`) and `token=` value is replaced by `[redacted token]`, every other secret a trail masks by `[masked secret]` ([Secrets in a trail](/docs/guide/secrets-in-trails/#what-it-masks)), and a message or field value is cut at 2000 characters. A browser's message is cut like that before it is stored.

When the instance has no log store (a server run by hand), the call is refused with "this instance keeps no logs". When OpenObserve does not answer, it fails with a conflict naming the log store and telling you to retry, never an empty list. When the lines are too large for one answer, the conflict says to narrow the time range or the filters.

An agent can use these reads to [triage a bug in Nexul](/docs/guide/triage/) and file it as an issue.

### Patterns in a noisy window

With `group: "patterns"`, or `?group=patterns`, the same filters answer with what the lines come to: 4,000 repeats of one message are one row. Look at a busy window this way first, then read the lines behind the row you care about.

`patterns` lists them, the most frequent first and the newest first among equals. Each one has:

- `pattern`, the first line of the message with the parts that vary masked, and `error`, the same for the line's error: its `error`, `err` or `exception_message` field. Lines with the same message and different errors are different patterns, since most of Nexul's own messages are constant. The masks are `<id>`, `<num>`, `<time>`, `<ip>`, `<url>`, `<email>`, `<hex>`, `<secret>`, and `<value>` for what stands in quotes or after `key=`; the names in a JSON object stay. `<*>` stands where otherwise alike lines have different words, so `open doc <id>: <*>` can cover more than one cause.
- `count`, `first_seen`, `last_seen`, `level` and `source`.
- `example` and `example_error`, one line's message and error as a plain read shows them.
- `text`, to pass back as the `text` filter: it finds every line the pattern counted. It searches the message alone, so it also finds lines with the same message and another error. It is left out when the message has no words of its own.

`items` is empty, and `total`, `has_more` and `next_offset` count patterns. `lines` says how much of the window they stand for: `matched` lines passed the filters, and the patterns count `covered` of them. One read takes the 1,000 most frequent different messages, compared before anything is masked, so a window with more of them leaves some out, and counts too few lines for a message with an id in it. When `covered` is below `matched`, narrow the time range or the filters.

### What sets slow or failed work apart

Ask this when the instance is slow or something keeps failing and you don't know where to look. With `group: "outliers"`, Nexul compares the requests and tool calls that failed, those logged at `warn` or `error`, with the ones that didn't. Add `slower_than: "500ms"` to compare the slow ones with the quick ones instead. It goes through the fields of their lines one by one and ranks them by how differently the values are spread, so the cause is usually at the top: one route, one tool, one account.

Only lines with a `duration` take part, on both sides, and the other filters narrow both. The answer's `outliers` has:

- `selected` and `rest`, the slow or failed work and the other. `matched` is how many lines there are and `covered` how many were compared. Of more than 1,000 slow or failed lines, about 900 spread evenly over the whole window are read. The rest is read the same way, its requests and its tool calls each by themselves.
- `kinds`, how much of each side is a `request` and how much a `tool call`. The fields are then compared like with like: slow tool calls with other tool calls, and slow requests with other requests. A kind with fewer than 5 others to compare with is left out.
- `fields`, at most 15, the most telling first. `score` runs from 0, spread alike, to 1, nothing in common. `values` are the ones that differ most, up to 5, first those the selected work has more of, each with its share of both sides. `absent` stands for lines without the field.
- `examples`, up to 5 of the selected lines that have the first value of the first field. To see what else happened during one, read again with its `trace_id`, or its `request_id`, as the `trace_id` filter.
- `note`, when a kind was left out, or when `fields` is empty: nothing failed or was that slow, fewer than 5 lines on a side are too few to compare, or no field differs by more than chance would explain.

A quick request's line stands for ten, and its share counts it so. Ids that differ on nearly every line are left out, and so is what differs by definition: the message, level, status and error of failed work, and the duration of slow work. When failed work is compared, `duration` is one of the fields, in steps such as `100ms to 1s`.

A high score says the two go together, not that one causes the other, and one client that sends the same slow call fifty times counts as fifty. A request Nexul refused, such as one answered 404, is not counted as failed.

## Failed events

What happens in Nexul is passed on as events: a merged pull request moves a ticket, a crash files one. When the code behind such a step fails for good after several tries, or an automation [can't read an event](/docs/guide/automations/#an-event-it-cant-read), the event is kept under **Settings → Instance → Failed events** with its kind, when it failed and why.

- **Replay** sends one again once the cause is fixed. Only what didn't handle it the first time runs. It takes permission to change the instance's settings; reading the list takes permission to read them.
- **Delete** is for the Owner alone, signed in to the web app: tick the ones that no longer matter, or **Delete all** that are listed. Nexul asks once. A deleted event can't be replayed, and what it should have set off never happens. The audit log keeps how many were deleted and of which kinds.

An event can be replayed for up to 180 days. Entries stay until someone replays or deletes them. Agents list and replay them with `dead_letter_list` and `dead_letter_replay`, and can't delete them.

## Who can read them

Reading takes `logs:read`, the **Logs** instance area. The instance Owner holds it. Nobody else does until the Owner hands it out: in **Settings**, open an instance entry's **Access** card, choose **The instance's logs**, and allow **Read the instance's logs** for a role or a person. `instance_get` itself still needs `instance:read`, so a role that should read logs needs both. See [People and access](/docs/guide/people-and-access/#instance-permissions) for how instance areas work.

Holding Logs does not open OpenObserve. Whoever holds it sees exactly what the filter above lets out, and nothing the Owner's password could reach.

## Opening OpenObserve yourself

The Owner can still go to OpenObserve directly, with the logs password.

1. Open `/openobserve/` on your instance, such as `https://nexul.example.com/openobserve/`.
2. Sign in as `nexul@nexul.local` with the logs password. The installer printed it, and it is saved as `NEXUL_LOGS_PASSWORD` in the install directory's `.env`.
3. Look in the `nexul` stream of the `default` organization.

OpenObserve's own login guards this page, not Nexul's, and the password sees every stream and setting. OpenObserve listens on localhost only and the server passes `/openobserve/` through to it, so there is no extra port to open.

OpenObserve has its own MCP server too. Point your MCP client at `https://<instance>/openobserve/api/default/mcp` (Streamable HTTP) with a basic `Authorization` header made from the logs email and password:

```sh
echo "Authorization: Basic $(printf '%s' "$NEXUL_LOGS_EMAIL:$NEXUL_LOGS_PASSWORD" | base64 | tr -d '\n')"
```

That road knows nothing of Nexul's people or its redaction, so keep it for yourself and give agents `instance_get`.

## Play runs as traces

The Owner can have every [play run](/docs/guide/plays/) that ends sent to OpenObserve as one trace, to see where a run spent its time in OpenObserve's **Traces** view. It is off until turned on: in **Settings**, open **Instance** and switch on **Send play runs as traces** on the **Play traces** card (on the phone, **Play traces**, under **All** in the menu), or call `instance_update` with `play_traces: true`. Turning it on takes `instance:write`; reading it, `instance:read`. An instance with no log store can't turn it on.

Each trace is one run: an `invoke_agent` span from start to end, a `turn` span for each turn (a message you send to the run opens the next one), and an `execute_tool` span for each tool call under its turn, named after the tool, such as `execute_tool Bash`. A question the run asked is an event on its turn. The trail keeps only when each step last changed, so a tool's span starts where the step before it ended.

What a span carries: the run's id (the trace id is the run's id without its dashes), the play's id and name, the ticket, doc or stack it ran on and its project and workspace as ids, the model, the outcome, whether it stalled, an error code for a failed run, counts of turns, tool calls and questions, and each tool's name and call id. The run and its turns carry their token counts (`gen_ai.usage.input_tokens`, `gen_ai.usage.output_tokens`, `gen_ai.usage.cache_read.input_tokens`) where [every token up to the last reply was counted](/docs/guide/running-plays/#follow-a-run); a missing one is unknown, not zero. The names follow OpenTelemetry's GenAI conventions (`gen_ai.agent.name`, `gen_ai.tool.name`, `gen_ai.request.model`); Nexul's own are under `nexul.`, such as `nexul.run.outcome`.

What never leaves: prompts, what the agent wrote, tool arguments and results, file contents, messages, the run's error text, and anyone's name or email. A tool whose name is not a plain identifier, or a tool or play name that looks like a secret the trail would mask, is sent as `other`. Single model calls are not in the trace, because T3 Code reports tokens per turn only.

Traces go to the same log store the server's logs go to, with the same login: the bundled OpenObserve, or on a [server run by hand](#a-server-run-by-hand) whatever OTLP backend `NEXUL_OTLP_ENDPOINT` names. OpenObserve keeps them in a traces stream of its own, so their retention is set apart from the logs'. Sending never slows or fails a run: at most 64 runs wait to be sent, a batch the log store refuses or doesn't answer within 10 seconds is dropped and not sent again, and turning the switch off drops what still waits. The card counts what was sent and dropped since the server started, and a restart loses what was waiting. To stop, switch it off; traces already sent stay in OpenObserve until its retention removes them.

## The logs credentials

`nexul install` generates these into the install directory's `.env` and keeps them on every re-run:

| Variable | What it is |
| --- | --- |
| `NEXUL_LOGS_EMAIL` | The OpenObserve login email |
| `NEXUL_LOGS_PASSWORD` | The OpenObserve login password |
| `NEXUL_LOGS_TOKEN` | The token the server sends logs with |

OpenObserve reads them only on its first start. Don't edit them in `.env` afterwards, and keep the email as it is: the server sends logs as that user, with that token, and reads them back with that email and password. `nexul upgrade` hands the server the email and password, so an install made before logs could be read gets them on its next upgrade. Changing the password inside OpenObserve makes the server's reads fail until `.env` and the server's service match it again.

## A server run by hand

A server you start yourself has no OpenObserve. Send its logs to any OTLP/HTTP backend:

| Variable | What it sets |
| --- | --- |
| `NEXUL_OTLP_ENDPOINT` | The backend's base URL; `/v1/logs` is added |
| `NEXUL_OTLP_USER` | The basic auth user |
| `NEXUL_OTLP_TOKEN` | The basic auth token |

Without `NEXUL_OTLP_ENDPOINT`, logs go to stderr only, and reading them through Nexul is refused.
