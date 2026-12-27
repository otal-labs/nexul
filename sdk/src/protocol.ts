import type { StepReport } from "./step.ts";

// Mirrors internal/automations/protocol.go's Frame exactly (ADR 0046): the flat
// JSON wire message both sides speak. Keep this file in lockstep with that
// one by hand — it's small and rarely changes, so generating it isn't worth
// the machinery the event catalog needed.

export type FrameType =
  | "announce"
  | "hello"
  | "event"
  | "ping"
  | "run"
  | "run_started"
  | "run_log"
  | "run_finished"
  | "run_crashed"
  | "step_started"
  | "step_go"
  | "step_finished";

export type RunOutcome = "success" | "failure";

export interface Frame {
  type: FrameType;
  name?: string;
  description?: string;
  subscriptions?: string[];
  config_schema?: unknown;
  config_values?: unknown;
  // What a run by hand asks for, on an announce of an automation that has an onRun handler.
  run_inputs?: unknown;
  secrets?: Record<string, string>;
  run_id?: string;
  event_id?: string;
  topic?: string;
  payload?: unknown;
  log?: string;
  outcome?: RunOutcome;
  error?: string;
  // What the server supports, on a hello; "steps" means it stores step results, "pings" that it sends a frame every 30 s,
  // "step_go" that it answers a step_started, which a step waits for.
  features?: string[];
  // The done steps' results by name, on an event.
  steps?: Record<string, unknown>;
  attempts?: number;
  started_at?: number;
}

export function announceFrame(name: string, description: string, subscriptions: string[], configSchema: unknown, runInputs?: unknown): Frame {
  return { type: "announce", name, description, subscriptions, config_schema: configSchema, ...(runInputs !== undefined ? { run_inputs: runInputs } : {}) };
}

export function runStartedFrame(runId: string): Frame {
  return { type: "run_started", run_id: runId };
}

// The server ends a connection over a frame past 2 MB, and a character can take 6 bytes in one.
const MAX_TEXT = 256 * 1024;

const cut = (text: string): string => (text.length > MAX_TEXT ? `${text.slice(0, MAX_TEXT)}… (cut)\n` : text);

export function runLogFrame(runId: string, log: string): Frame {
  return { type: "run_log", run_id: runId, log: cut(log) };
}

export function runFinishedFrame(runId: string, outcome: RunOutcome): Frame {
  return { type: "run_finished", run_id: runId, outcome };
}

export function runCrashedFrame(runId: string, error: string): Frame {
  return { type: "run_crashed", run_id: runId, error: cut(error) };
}

export function stepStartedFrame(runId: string, name: string): Frame {
  return { type: "step_started", run_id: runId, name };
}

export function stepFinishedFrame(runId: string, r: StepReport): Frame {
  const frame: Frame = { type: "step_finished", run_id: runId, name: r.name, outcome: r.ok ? "success" : "failure", attempts: r.attempts, started_at: r.startedAt };
  if (r.ok) frame.payload = r.result;
  if (r.error !== undefined) frame.error = cut(r.error);
  return frame;
}
