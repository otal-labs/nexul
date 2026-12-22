import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { cut, type DryCall } from "./dry-run-recorder.ts";
import { log } from "./log.ts";

// DryRunSpec is one dry run as the server hands it over; Go's DryRunJob mirrors it.
export interface DryRunSpec {
  id: string;
  // Reads as the automation and is refused every write, until the dry run ends.
  token: string;
  automation_id: string;
  workspace_id: string;
  code: string;
  topic: string;
  // True runs on the topic's sample event, and payload is absent.
  sample: boolean;
  payload?: unknown;
  config_values: unknown;
  secret_names: string[];
}

export interface DryRunJob extends DryRunSpec {
  server_url: string;
  timeout_ms: number;
  // When the host ends the process whatever the code does.
  end_ms: number;
  memory_mb: number;
}

export type DryRunMessage =
  | { type: "call"; call: DryCall }
  | { type: "log"; line: string }
  | { type: "end"; outcome: "success" | "failure"; returned?: string; error?: string };

export interface DryRunReport {
  outcome: "success" | "failure";
  returned?: string;
  error?: string;
  duration_ms: number;
  logs: string;
  calls: DryCall[];
  // True once calls or logs went past what a report holds.
  truncated: boolean;
}

export interface DryRunLimits {
  timeoutMs: number;
  // How long past its timeout a process that does not answer is left before it is ended.
  graceMs: number;
  memoryMb: number;
}

// The server waits 60 seconds for the report, so a host with a longer run timeout still dry runs for 30.
export const dryRunLimits = (runTimeoutMs: number): DryRunLimits => ({ timeoutMs: Math.min(runTimeoutMs, 30_000), graceMs: 3000, memoryMb: 512 });

const MAX_CALLS = 200;
const MAX_LOGS = 64 * 1024;

export const DRY_RUN_ARG = "dry-run-child";

// A compiled binary runs itself again; from source Bun runs this host's main again.
const SELF = import.meta.url.endsWith(".ts") ? [process.execPath, fileURLToPath(new URL("./main.ts", import.meta.url))] : [process.execPath];

// What a process needs to start and to trust the instance's certificate; the rest of the host's environment, which names
// its credential file, stays with the host.
const KEPT_ENV = ["SystemRoot", "windir", "TZ", "LANG", "NODE_EXTRA_CA_CERTS"];

// Nothing listens there, so Bun's own requests to anywhere but the instance end at once, whatever name code finds them by.
const NOWHERE = "http://127.0.0.1:9";

function childEnv(dir: string, serverUrl: string): Record<string, string | undefined> {
  const kept = Object.fromEntries(KEPT_ENV.flatMap((name) => (process.env[name] === undefined ? [] : [[name, process.env[name]]])));
  return { ...kept, HTTP_PROXY: NOWHERE, HTTPS_PROXY: NOWHERE, NO_PROXY: new URL(serverUrl).host, TMPDIR: dir, TMP: dir, TEMP: dir, HOME: dir };
}

// runDryRun runs the job's code in a process of its own and collects what it did, also when it had to be ended.
export async function runDryRun(spec: DryRunSpec, serverUrl: string, limits: DryRunLimits): Promise<DryRunReport> {
  const dir = mkdtempSync(join(tmpdir(), "nexul-dry-run-"));
  const report: DryRunReport = { outcome: "failure", duration_ms: 0, logs: "", calls: [], truncated: false };
  const startedAt = Date.now();
  let ended = false;
  let late = false;

  const onMessage = (raw: unknown) => {
    if (ended) return;
    const msg = messageOf(raw) ?? { type: "end", outcome: "failure", error: "the code sent the host a message no dry run sends" };
    if (msg.type === "end") {
      ended = true;
      const { type: _, ...end } = msg;
      Object.assign(report, end);
      proc.kill("SIGKILL");
      return;
    }
    const room = msg.type === "call" ? report.calls.length < MAX_CALLS : report.logs.length + msg.line.length < MAX_LOGS;
    if (!room) {
      report.truncated = true;
      return;
    }
    if (msg.type === "call") report.calls.push(msg.call);
    if (msg.type === "log") report.logs += `${msg.line}\n`;
  };

  const proc = Bun.spawn([...SELF, DRY_RUN_ARG], {
    cwd: dir,
    env: childEnv(dir, serverUrl),
    stdio: ["ignore", "ignore", "ignore"],
    serialization: "json",
    ipc: onMessage,
  });
  const job: DryRunJob = { ...spec, server_url: serverUrl, timeout_ms: limits.timeoutMs, end_ms: limits.timeoutMs + limits.graceMs, memory_mb: limits.memoryMb };
  proc.send(job);
  const deadline = setTimeout(() => {
    late = true;
    proc.kill("SIGKILL");
  }, limits.timeoutMs + limits.graceMs);
  await proc.exited;
  clearTimeout(deadline);
  rmSync(dir, { recursive: true, force: true });
  report.duration_ms = Date.now() - startedAt;
  if (!ended) report.error = whyEnded(late, proc.signalCode, limits);
  return report;
}

const isRecord = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null;
const isText = (v: unknown): v is string => typeof v === "string";
const isTextOrNone = (v: unknown): v is string | undefined => v === undefined || isText(v);
const KINDS = ["api", "web", "connection", "program"];

function callOf(v: unknown): DryCall | undefined {
  if (!isRecord(v)) return undefined;
  const { kind, method, target, body, status, made_up } = v;
  if (!KINDS.includes(kind as string) || !isText(method) || !isText(target) || !isTextOrNone(body) || typeof made_up !== "boolean") return undefined;
  if (status !== undefined && !Number.isInteger(status)) return undefined;
  return { kind: kind as DryCall["kind"], method: cut(method, 100), target: cut(target), made_up, ...(body && { body: cut(body) }), ...(status !== undefined && { status: status as number }) };
}

// The code runs beside what sends these, so it can send anything: a message is rebuilt from what it should hold, and one
// that isn't a dry run's is undefined.
function messageOf(raw: unknown): DryRunMessage | undefined {
  if (!isRecord(raw)) return undefined;
  if (raw.type === "log" && isText(raw.line)) return { type: "log", line: cut(raw.line) };
  if (raw.type === "call") {
    const call = callOf(raw.call);
    return call && { type: "call", call };
  }
  const { outcome, returned, error } = raw;
  if (raw.type !== "end" || (outcome !== "success" && outcome !== "failure") || !isTextOrNone(returned) || !isTextOrNone(error)) return undefined;
  return { type: "end", outcome, ...(returned !== undefined && { returned: cut(returned) }), ...(error !== undefined && { error: cut(error) }) };
}

function whyEnded(late: boolean, signal: NodeJS.Signals | number | null, limits: DryRunLimits): string {
  if (late) return `the code never let go and was ended after ${limits.timeoutMs + limits.graceMs}ms`;
  if (signal === "SIGKILL") return `the code was ended for using more than ${limits.memoryMb} MB of memory`;
  return "the code ended its process before the handler returned";
}

export interface DryRunner {
  // Starts each dry run beside the poll that brought it; none is waited for.
  start(specs: DryRunSpec[]): void;
}

const OTHER_WORKSPACE = "this automations host holds a 1Password token for another workspace, so it did not run the code";

// serves is the rule every automation on this host passes (ADR 0182): the server refuses what breaks it, but learns of a new
// token only once the host has reported it.
export function dryRunner(
  serverUrl: string,
  limits: DryRunLimits,
  serves: (workspaceId: string) => boolean,
  report: (id: string, report: DryRunReport) => Promise<void>,
): DryRunner {
  const one = async (spec: DryRunSpec): Promise<void> => {
    try {
      if (!serves(spec.workspace_id)) {
        log("error", `dry run not run: ${OTHER_WORKSPACE}`, { automationId: spec.automation_id });
        return await report(spec.id, { outcome: "failure", error: OTHER_WORKSPACE, duration_ms: 0, logs: "", calls: [], truncated: false });
      }
      log("info", "dry run started", { automationId: spec.automation_id, topic: spec.topic });
      await report(spec.id, await runDryRun(spec, serverUrl, limits));
    } catch (err) {
      log("error", "dry run failed", { automationId: spec.automation_id, error: err instanceof Error ? err.message : String(err) });
    }
  };
  return { start: (specs) => specs.forEach((spec) => void one(spec)) };
}
