// The thread a dry run's code runs in, inside a process of its own (ADR 0500). It imports none of the modules stopWaysOut
// changes: Bun keeps what a module exported when a file here first imported it, so the script would get the real one.
import { writeFileSync } from "node:fs";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import type { MessagePort } from "node:worker_threads";
import { ApiClient } from "@otal-labs/nexul-sdk/api-client";
import type { Automation } from "@otal-labs/nexul-sdk/automation";
import { buildCtx, eventRepository } from "@otal-labs/nexul-sdk/context";
import { eventFixtures } from "@otal-labs/nexul-sdk/testing";
import { cut, recordingFetch, stopWaysOut, type DryCall } from "./dry-run-recorder.ts";
import type { DryRunJob, DryRunMessage } from "./dry-run.ts";

type End = Extract<DryRunMessage, { type: "end" }>;

const textOf = (value: unknown): string => {
  if (typeof value === "string") return value;
  return JSON.stringify(value) ?? String(value);
};

const messageOf = (err: unknown): string => cut(err instanceof Error ? err.message : String(err));

function captureConsole(log: (message: string) => void): void {
  const capture = (...args: unknown[]) => log(args.map(textOf).join(" "));
  Object.assign(console, { log: capture, info: capture, warn: capture, error: capture, debug: capture });
}

async function runHandler(job: DryRunJob, emitLog: (message: string, meta?: Record<string, unknown>) => void, api: ApiClient): Promise<End> {
  const file = join(process.cwd(), "bundle.mjs");
  writeFileSync(file, job.code);
  const { default: automation } = (await import(pathToFileURL(file).href)) as { default?: Automation };
  if (!automation) throw new Error("the version's code has no default export");
  const handler = automation.getHandler(job.topic);
  if (!handler) throw new Error(`this version has no handler for ${job.topic}; it hears ${automation.subscriptions.join(", ") || "nothing"}`);
  const payload = (job.sample ? eventFixtures[job.topic as keyof typeof eventFixtures] : job.payload) as never;
  if (payload === undefined) throw new Error(`this host knows no sample of ${job.topic}; pick a past event`);
  // Shown by name only: the values never leave the server.
  const secrets = Object.fromEntries(job.secret_names.map((name) => [name, `[secret ${name}]`]));
  const ctx = buildCtx(api, (job.config_values ?? {}) as never, secrets, emitLog, eventRepository(job.topic, payload));
  const returned = await handler(payload, ctx);
  return { type: "end", outcome: returned === true ? "success" : "failure", returned: cut(textOf(returned)) };
}

async function main(job: DryRunJob, tell: (message: DryRunMessage) => void): Promise<void> {
  const onCall = (call: DryCall) => tell({ type: "call", call });
  const realFetch = globalThis.fetch;
  const fetchImpl = recordingFetch({ serverUrl: job.server_url, token: job.token, realFetch, onCall });
  stopWaysOut(fetchImpl, onCall);

  const emitLog = (message: string, meta?: Record<string, unknown>) =>
    tell({ type: "log", line: cut(JSON.stringify({ ts: new Date().toISOString(), message, ...meta })) });
  captureConsole(emitLog);

  const api = new ApiClient({ baseUrl: job.server_url, token: job.token, fetchImpl });
  const failed = (err: unknown): End => ({ type: "end", outcome: "failure", error: messageOf(err) });
  const stray = new Promise<End>((resolve) => {
    process.on("uncaughtException", (err) => resolve(failed(err)));
    process.on("unhandledRejection", (err) => resolve(failed(err)));
  });
  const late = new Promise<End>((resolve) => setTimeout(() => resolve(failed(new Error(`handler timed out after ${job.timeout_ms}ms`))), job.timeout_ms));
  tell(await Promise.race([runHandler(job, emitLog, api).catch(failed), stray, late]));
}

// The global scope of a thread, whose postMessage the script may replace once it loads.
const scope = globalThis as unknown as Pick<MessagePort, "postMessage"> & { addEventListener(type: "message", fn: (ev: { data: DryRunJob }) => void, opts: { once: true }): void };
const post = scope.postMessage.bind(scope);
scope.addEventListener("message", (ev) => void main(ev.data, post), { once: true });
