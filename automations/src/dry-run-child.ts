// The process a dry run gets of its own (ADR 0500): the host's credential is not in its environment, none of the host's
// other automations is beside it, and a loop or a leak ends with it. Its main thread watches the one the code runs in.
import { Worker } from "node:worker_threads";
import type { DryRunJob, DryRunMessage } from "./dry-run.ts";

const WORKER_ENTRY = new URL(import.meta.url.endsWith(".ts") ? "./dry-run-worker.ts" : "./dry-run-worker.js", import.meta.url);

export async function dryRunChild(): Promise<void> {
  const job = await new Promise<DryRunJob>((resolve) => process.once("message", (m) => resolve(m as DryRunJob)));
  const tell = (message: DryRunMessage) => void process.send?.(message);
  const worker = new Worker(WORKER_ENTRY);
  worker.on("message", tell);
  worker.on("error", (err: Error) => tell({ type: "end", outcome: "failure", error: err.message }));
  worker.on("exit", () => process.exit(0));
  worker.postMessage(job);
  // Bun enforces no memory limit itself, and code busy in a loop never yields to a check in its own thread.
  setInterval(() => {
    if (process.memoryUsage().rss > job.memory_mb * 1024 * 1024) process.kill(process.pid, "SIGKILL");
  }, 100);
}
