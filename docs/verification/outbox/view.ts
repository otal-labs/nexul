export const title = "One event from its outbox row to each subscriber's handler";

const row: Record<string, string> = {
  none: "Not written",
  unpub: "Waiting for the relay",
  pub: "Marked published",
};

const has = (v: any, s: string) =>
  v.effects[s].e1 > 0
    ? "Handled"
    : (Object.values(v.q[s]) as string[]).includes("e1") || v.sub[s].ev === "e1"
      ? "Has the event"
      : "Does not have it";

export const state = (v: any) => ({
  "Outbox row": row[v.outbox.e1],
  "Dead letter": v.dl.e1 ? "Kept" : "None",
  "Deduped subscriber": has(v, "s1"),
  "Subscriber without dedupe": has(v, "s2"),
});

const labels: Record<string, string> = {
  WriteCommits: "a write commits with its row",
  WriteRollsBack: "a write rolls back",
  RelayTakesWake: "the relay wakes",
  RelayReadsBatch: "the relay reads the unpublished rows",
  RelayPublishes: "the relay hands the event to the subscribers",
  RelayMarks: "the relay marks the row published",
  RelaySleeps: "the relay sleeps",
  RelayWakesOnCommit: "a commit wakes the relay",
  RelayTicks: "the fallback poll fires",
  DeliverySettles: "every subscriber is done, the row is marked",
  SubTakes: "a subscriber takes the event",
  SubSkipsSeen: "a subscriber skips an event it already handled",
  SubFindsNew: "a subscriber finds the event new",
  HandlerSucceeds: "a handler succeeds",
  HandlerFails: "a handler fails",
  SubRecords: "a subscriber records its receipt",
  SubDeadLetters: "the event is dead-lettered",
  SubPutFails: "the dead-letter write fails",
  ReplayReads: "someone replays the dead letter",
  ReplayPublishes: "the replay republishes the event",
  ReplayDeletes: "the replay deletes the dead letter",
  ReplayRequeues: "someone replays the dead letter",
  ServerCrashes: "the server crashes and boots",
};

export const step = (action: string) => labels[action] ?? action;
