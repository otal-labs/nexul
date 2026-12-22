// Mirrors internal/plays/pipelines.go: a workspace's named list of ticket plays and gates, and one going on a ticket.
export type PipelineStepKind = "play" | "gate";

export interface PipelineStep {
  kind: PipelineStepKind;
  // A gate's name, or its play's label: missing for a play that was deleted or the viewer can't see.
  name?: string;
  play_id?: string;
  // Only this role's holders decide the gate; without one, whoever may change the ticket.
  role_id?: string;
  role?: string;
}

export interface Pipeline {
  id: string;
  workspace_id: string;
  name: string;
  steps: PipelineStep[];
  // Sent back with a start, so one that changed since it was read is refused.
  rev: number;
  updated_by: string;
  updated_at: string;
}

export type PipelineState = "running" | "waiting" | "stopped" | "done" | "cancelled";

export interface PipelineEntry {
  step: number;
  outcome: "done" | "failed" | "approved" | "sent_back";
  by?: string;
  note?: string;
  trail_id?: string;
  to?: number;
  at: string;
}

export interface PipelineRun {
  id: string;
  pipeline_id: string;
  name: string;
  ticket_id: string;
  // Who started it; its plays run as them, on their own computers.
  person_id: string;
  steps: PipelineStep[];
  step: number;
  state: PipelineState;
  reason?: string;
  log: PipelineEntry[];
  // Sent back with a decision, so one made on an older page is refused.
  rev: number;
  started_at: string;
  ended_at?: string;
  can_decide: boolean;
}

export const pipelineStepName = (step: PipelineStep): string => step.name || (step.kind === "play" ? "A play you can't see" : "Gate");

export const pipelineGateDecides = (step: PipelineStep): string => {
  if (!step.role_id) return "Anyone who can edit the ticket decides";
  return step.role ? `${step.role} decides` : "The role that decides it was deleted, so nobody can";
};

export const pipelineOpen = (run: PipelineRun): boolean => run.state === "running" || run.state === "waiting" || run.state === "stopped";

export type PipelineStepState = "ahead" | "running" | "waiting" | "stopped" | "done";

// Where one step stands: those before the one the run is at are done, those after are ahead, also after a send back.
export const pipelineStepState = (run: PipelineRun, index: number): PipelineStepState => {
  if (run.state === "done" || index < run.step) return "done";
  if (index > run.step || run.state === "cancelled") return "ahead";
  return run.state;
};

// The newest thing that happened at a step, for the line under it.
export const pipelineStepEntry = (run: PipelineRun, index: number): PipelineEntry | undefined => [...run.log].reverse().find((e) => e.step === index);

// The earlier plays a gate may send the work back to, nearest first, as [index, name].
export const pipelineSendBackSteps = (run: PipelineRun): [number, string][] =>
  run.steps.flatMap((s, i): [number, string][] => (s.kind === "play" && i < run.step ? [[i, pipelineStepName(s)]] : [])).reverse();
