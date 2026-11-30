const words: Record<string, string> = {
  queued: "Waiting",
  dispatching: "Starting",
  started: "Started",
  skipped: "Skipped",
  cancelled: "Cancelled",
};

const running = (v: any) => (v.trails as any[]).filter((t) => t.active);

export const title = "A queued run, the ticket it works on, and the computer it lands on";

export const state = (v: any) => {
  const onTicket = running(v).filter((t) => t.target === "T1").length;
  const onComputer = running(v).length;
  return {
    "Queued run on the ticket": v.down ? "Server down" : words[v.status.i1],
    Ticket: ["No run going", "One run going", "Two runs going"][onTicket],
    Computer: onComputer === 0 ? "Idle" : onComputer === 1 ? "Full" : "Over its runs at once",
  };
};

const labels: Record<string, string> = {
  DispatcherReadsItem: "the queue picks the run",
  DispatcherSeesTicketBusy: "the queue sees the ticket busy",
  DispatcherSeesTicketFree: "the queue sees the ticket free",
  DispatcherChecksLock: "the queue checks one at a time",
  DispatcherRechecksPerson: "the queue checks the run again",
  DispatcherFindsPersonChanged: "the queue finds the auto play runs as someone else",
  DispatcherMarksDispatching: "the queue starts the run",
  DispatcherTakesStarterLock: "the queue waits its person's turn",
  DispatcherFindsComputerFull: "the computer is full, the run waits",
  DispatcherFindsRoom: "the computer has room",
  DispatcherRefusedBusy: "the start is refused, the run waits",
  DispatcherPassesRefuse: "the start finds the ticket free",
  DispatcherCreatesTrail: "the queued run starts working",
  DispatcherInsertFindsFull: "the start finds the computer full, the run waits",
  DispatcherMarksStarted: "the run is marked started",
  PressRefusedBusy: "the press is refused, ticket busy",
  PressCreatesTrail: "a pressed run starts working",
  ContinueRun: "someone continues the earlier run",
  ContinueRefused: "the continue is refused, ticket busy",
  ContinuePasses: "the continue finds the ticket free",
  ContinueSaves: "the earlier run works again",
  RunEnds: "a run ends",
  CancelQueued: "someone cancels a waiting run",
  ChangeAutoPlayPerson: "the auto play's person changes from A to B",
  HandlerListsQueued: "waiting runs move to the new person",
  HandlerMovesOne: "waiting runs move to the new person",
  HandlerDone: "waiting runs move to the new person",
  ServerCrashes: "the server crashes",
  ServerBoots: "the server boots and settles starting runs",
  Settled: "nothing left to do",
};

const presser = (from: any, to: any) => ["A", "B"].find((p) => from.ppc[p] !== to.ppc[p]) ?? "";

export const step = (action: string, from: any, to: any) => {
  if (action === "PressRun") return `${presser(from, to)} presses Run`;
  if (action === "PressTakesStarterLock") return `${presser(from, to)}'s press takes their turn`;
  if (action === "PressPassesRefuse") return `${presser(from, to)}'s press finds the ticket free`;
  return labels[action] ?? action;
};
