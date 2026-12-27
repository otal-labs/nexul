import { formatDurationMs } from "@nexul/client-core/duration";

// Mirrors internal/automations/runs.go's RunOutcome and StepStatus.
export type AutomationRunOutcome = "success" | "failure" | "crash";
export type AutomationStepStatus = "done" | "failed";

// Mirrors internal/automations/runs.go's Step: one durable step of an event's handler.
export interface AutomationRunStep {
  name: string;
  run_id: string;
  status: AutomationStepStatus;
  result?: unknown;
  error?: string;
  attempts: number;
  started_at: string;
  finished_at: string;
}

// Mirrors internal/automations/runs.go's Run: one delivery attempt's execution report and logs.
export interface AutomationRun {
  id: string;
  automation_id: string;
  event_topic: string;
  event_id: string;
  outcome: AutomationRunOutcome;
  error?: string;
  started_at: string;
  finished_at: string;
  duration_ms: number;
  logs: string;
  created_at: string;
  // Who ran it by hand and the values they gave; absent on a run an event started.
  started_by?: string;
  inputs?: Record<string, string | number | boolean>;
  // Only a single run's read carries them: its event's durable steps, shared by every run of that event.
  steps?: AutomationRunStep[];
}

export const runOutcomeWords: Record<AutomationRunOutcome, { word: string; past: string }> = {
  success: { word: "Success", past: "succeeded" },
  failure: { word: "Failure", past: "failed" },
  crash: { word: "Crash", past: "crashed" },
};

// What starting a run by hand answers: the run, or "running" for one that takes longer than the call waits.
export interface AutomationStartedRun extends Omit<AutomationRun, "outcome"> {
  outcome: AutomationRunOutcome | "running";
}

export const RUN_BY_HAND = "Run by hand";

export const runStartedByHand = (run: Pick<AutomationRun, "started_by">): boolean => !!run.started_by;

// What started a run: someone's press, or the event it handled.
export const runStart = (run: Pick<AutomationRun, "started_by" | "event_topic">): string => (runStartedByHand(run) ? RUN_BY_HAND : run.event_topic);

// A done step's result is handed back to a later delivery instead of running again, so its row names the run that did it.
export const KEPT_FROM_EARLIER = "Kept from an earlier run";

export const keptFromEarlier = (step: AutomationRunStep, runId: string): boolean => step.run_id !== runId;

// "3 tries · 1.2s": the tries only once it was tried again, then how long the step took.
export const stepTiming = (step: AutomationRunStep): string => {
  const took = formatDurationMs(Date.parse(step.finished_at) - Date.parse(step.started_at));
  return step.attempts > 1 ? `${step.attempts} tries · ${took}` : took;
};

// What starts it, for a list row: the one topic it hears, else the first and how many more; code that hears none may take runs by hand.
export const automationTrigger = (subscriptions: readonly string[], byHand = false): string => {
  if (subscriptions.length === 0) return byHand ? RUN_BY_HAND : "No events";
  if (subscriptions.length === 1) return subscriptions[0] ?? "";
  return `${subscriptions[0]} and ${subscriptions.length - 1} more`;
};
