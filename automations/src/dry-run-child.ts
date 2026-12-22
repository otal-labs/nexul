// The process a dry run gets of its own (ADR 0500): the host's credential is not in its environment, none of the host's
// other automations is beside it, and a loop or a leak ends with it. Its main thread watches the one the code runs in.
import { constants, setPriority } from "node:os";
import { Worker } from "node:worker_threads";
import type { DryRunJob } from "./dry-run.ts";

const WORKER_ENTRY = new URL(import.meta.url.endsWith(".ts") ? "./dry-run-worker.ts" : "./dry-run-worker.js", import.meta.url);

// The host ends the process first, and says why; this is for when the host is gone or stuck.
const LATER_THAN_HOST_MS = 5000;

// Exiting waits for the code's thread, which may never let go.
const end = () => process.kill(process.pid, "SIGKILL");

export async function dryRunChild(): Promise<void> {
  process.once("disconnect", end);
  const job = await new Promise<DryRunJob>((resolve) => process.once("message", (m) => resolve(m as DryRunJob)));
  // Before the code's thread starts, which takes it over: the host's live automations go first.
  setPriority(constants.priority.PRIORITY_LOW);
  const tell = (message: unknown) => void process.send?.(message);
  const worker = new Worker(WORKER_ENTRY);
  worker.on("message", tell);
  worker.on("error", (err: Error) => tell({ type: "end", outcome: "failure", error: err.message }));
  worker.on("exit", () => process.exit(0));
  worker.postMessage(job);
  const endsAt = Date.now() + job.end_ms + LATER_THAN_HOST_MS;
  // Bun enforces no memory limit itself, and code busy in a loop never yields to a check in its own thread.
  setInterval(() => {
    if (Date.now() > endsAt || process.memoryUsage().rss > job.memory_mb * 1024 * 1024) end();
  }, 100);
}
