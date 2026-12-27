# A play run is sent to the log store as one trace of its structure

A team wants to see where a play run spent its time, in the tracing view of the observability stack it already uses.
Nexul keeps that in the trail (ADR 0055), which nothing outside Nexul reads. This is the first version: the instance's
own log store, structure only. A collector the owner chooses, its headers from secret references, prompts in spans and
a link from a run to its trace come later.

Decision: when a run ends, the server renders its saved trail as one OpenTelemetry trace and posts it over OTLP/HTTP to
the log store the server's own logs go to, only while an owner has turned it on.

- **Off until turned on, instance-wide.** One switch in `play_trace_settings`, the row absent meaning off.
  `GET`/`PUT /api/instance/play-traces` and `instance_update`'s `play_traces` read and set it; reading takes
  `instance:read` and changing it `instance:write`, in the use-case. An instance without a log store (no
  `NEXUL_OTLP_ENDPOINT`) refuses to turn it on. Turning it off drops what still waits, and each send reads the switch
  again, so nothing more leaves.
- **Where to.** The same endpoint, basic-auth login and `stream-name` as the server's logs, with `/v1/traces`. That
  address is the operator's, set at install, never one a person types, so no new destination, credential or
  public-address check is needed yet; a chosen collector brings those (netguard at save and dial, a secret reference
  for its header).
- **Built after the fact, from what was saved.** A subscriber on `play.run_finished`, delivered from the outbox after
  the trail's last write commits, reads the trail. A run that ends twice (resumed, then ended again) is sent twice;
  the trace id is the trail id's own 16 bytes and each span id is a hash of the trail id and the span's place, so
  the second copy repeats the first one's spans and adds the new ones.
- **The tree.** A root `invoke_agent` span for the run (CLIENT, its start and end), a `turn` span for each turn (a
  message the person sent opens the next), and an `execute_tool <name>` span for each tool call under its turn. A
  question is an event on its turn. The trail keeps only when each step last changed, so a tool's span runs from the
  step before it to its own, or starts at its own time when a parallel call's result came first; calls run side by side overlap wrongly, and the 300 newest steps are all a trail keeps.
- **Structure only.** Ids (run, play, target, project, workspace, conversation, tool call), the play's name, the
  model, the provider, the outcome, whether it stalled, counts of turns, tool calls and questions, and an
  `error.type` code. Never a step's summary or detail (prompts, tool arguments and results, messages, files), the
  run's error text (it can name who stopped it), or any person. A tool name that is not a plain identifier
  (`[A-Za-z0-9_.:-]`, 64 at most), or a tool or play name the trail masker (`redact`) would hide, is sent as `other`, so no free text becomes a span name or reaches someone's
  dashboard; the root's name is fixed rather than the play's name. Strings are cut at 128 bytes.
- **Never in a run's way.** The subscriber only reads and queues and always returns nil. The queue holds 64 runs; past
  it a run is dropped. One goroutine waits on the queue (no timer) and posts up to 16 runs per request, once, with a
  10 second limit; a refusal or no answer drops them. Drops are counted by reason (`queue_full`, `unreachable`,
  `switched_off`), logged, and shown with the sent count on the settings card and in the API. A restart loses what
  waited.
- **GenAI attribute names** follow the GenAI semantic conventions as last published in OpenTelemetry semantic
  conventions v1.41.0 (development stability, since moved to their own repository): `gen_ai.operation.name`,
  `gen_ai.agent.id`, `gen_ai.agent.name`, `gen_ai.conversation.id`, `gen_ai.request.model`, `gen_ai.tool.name`,
  `gen_ai.tool.call.id`, `error.type`. The harness names (`claudeAgent`, `codex`) are not the convention's provider
  values, so they go in `nexul.run.provider`. Everything Nexul-specific is under `nexul.`.
- **No new module.** The request is built from the OTLP protobuf types (`go.opentelemetry.io/proto/otlp`) the log
  exporter already brought in and posted with `net/http`. The OTel trace SDK would add its exporter modules and a
  batch processor whose drops are not counted by reason, for spans that are all known at once when a run ends.

Not in this version: token counts and model-call spans, because the trail records neither (T3 Code reports per-turn
usage, which the trail does not keep yet); cost; content export; a chosen collector; a link from a run to its trace. ADR 0605 adds
the token counts and drops the model-call spans.
