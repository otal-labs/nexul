// GET/PUT /api/instance/play-traces: whether ended play runs go to the log store as traces, with what the exporter did since the server started.
export interface PlayTraces {
  enabled: boolean;
  // False when the instance has no log store, so there is nowhere to send them.
  available: boolean;
  sent: number;
  dropped: { queue_full: number; unreachable: number; switched_off: number };
}

export const PLAY_TRACES_LEAD = "Follow where a play run spent its time in OpenObserve, next to the instance's own logs.";

export const PLAY_TRACES_SWITCH = "Send play runs as traces";

export const PLAY_TRACES_SINCE = "Since the server started";

// What goes and what never does, or why the switch can't be turned on.
export const playTracesHint = (traces: PlayTraces): string =>
  traces.available
    ? "Each run that ends becomes one trace in the log store: the run, its turns and its tool calls, with times, tool names, the model and the outcome. Prompts, tool arguments and results, messages and people's names are never sent."
    : "This instance keeps no logs, so there is nowhere to send traces.";

export const droppedCount = (traces: PlayTraces): number => traces.dropped.queue_full + traces.dropped.unreachable + traces.dropped.switched_off;

export const playTracesCounts = (traces: PlayTraces): string => `${traces.sent} sent · ${droppedCount(traces)} dropped`;

// Empty while nothing was dropped.
export const playTracesDropped = (traces: PlayTraces): string =>
  droppedCount(traces) > 0
    ? `${traces.dropped.unreachable} not taken by the log store, ${traces.dropped.queue_full} over the queue, ${traces.dropped.switched_off} waiting when turned off. A dropped run is not sent again.`
    : "";
