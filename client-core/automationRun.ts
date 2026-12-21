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
  // Only a single run's read carries them: its event's durable steps, shared by every run of that event.
  steps?: AutomationRunStep[];
}

export const runOutcomeWords: Record<AutomationRunOutcome, { word: string; past: string }> = {
  success: { word: "Success", past: "succeeded" },
  failure: { word: "Failure", past: "failed" },
  crash: { word: "Crash", past: "crashed" },
};

// A done step's result is handed back to a later delivery instead of running again, so its row names the run that did it.
export const KEPT_FROM_EARLIER = "Kept from an earlier run";

export const keptFromEarlier = (step: AutomationRunStep, runId: string): boolean => step.run_id !== runId;

// "3 tries · 1.2s": the tries only once it was tried again, then how long the step took.
export const stepTiming = (step: AutomationRunStep): string => {
  const took = formatDurationMs(Date.parse(step.finished_at) - Date.parse(step.started_at));
  return step.attempts > 1 ? `${step.attempts} tries · ${took}` : took;
};

// What starts it, for a list row: the one topic it hears, else the first and how many more.
export const automationTrigger = (subscriptions: readonly string[]): string => {
  if (subscriptions.length === 0) return "No events";
  if (subscriptions.length === 1) return subscriptions[0] ?? "";
  return `${subscriptions[0]} and ${subscriptions.length - 1} more`;
};
