export const title = "One deploy from its request to the status it ends in";

const status: Record<string, string> = { pending: "Pending", healthy: "Healthy", failed: "Failed" };

const server = (v: any) => {
  if (v.down) return "Server down";
  if (v.job) return "On the runner's connection";
  if (v.pending) return "In the server's queue";
  if (v.st.req.pc !== "idle" || v.st.disp.pc !== "idle") return "Being handed to the runner";
  if (v.req !== "pub") return "Request waiting in the outbox";
  return "Nowhere";
};

const runner: Record<string, string> = {
  none: "Not started",
  running: "Running",
  done: "Finished",
  aborted: "Aborted, connection lost",
  stopped: "Stopped by a cancel",
};

export const state = (v: any) => ({
  Deploy: status[v.status],
  "Server side": server(v),
  Runner: runner[v.rjob],
});

const labels: Record<string, string> = {
  CancelChecks: "someone presses Cancel",
  CancelWrites: "the cancel is written",
  ReqTakes: "the server takes the request",
  ReqPicksRunner: "the server finds the runner idle",
  ReqQueues: "the server queues it",
  DispPops: "the queue hands it to the runner",
  StarterDenied: "the build's clone credential is refused",
  StarterClaims: "the server gives the runner the job",
  StarterSends: "the job goes to the runner",
  StarterChecks: "the server checks a cancel did not take the job",
  CancelFinds: "the cancel reaches the server's runner handler",
  CancelSendsFrame: "the cancel goes to the runner",
  CancelPublishes: "the cancel reports the deploy failed",
  RunnerReadsFrame: "the runner reads a frame",
  RunnerFinishes: "the runner finishes",
  ServerReadsResult: "the server reads the runner's result",
  RunnerDisconnects: "the runner disconnects",
  RunnerReconnects: "the runner reconnects",
  StatusLands: "the status is saved",
  ServerCrashes: "the server crashes",
  ServerBoots: "the server boots",
  Done: "nothing left to do",
};

export const step = (action: string) => labels[action] ?? action;
