import type { TrailState } from "@nexul/client-core/trail";

// Mirrors the Go backend's five fixed board stages (ADR 0022); a ticket play shows on exactly one.
export const PLAY_STAGES = ["backlog", "progress", "review", "testing", "done"] as const;
export type PlayStage = (typeof PLAY_STAGES)[number];

export const PLAY_STAGE_LABELS: Record<PlayStage, string> = {
  backlog: "Backlog",
  progress: "In progress",
  review: "Review",
  testing: "Testing",
  done: "Done",
};

// The kinds of value a play input takes (ADR 0293).
export const PLAY_INPUT_TYPES = ["text", "number", "choice", "boolean"] as const;
export type PlayInputType = (typeof PLAY_INPUT_TYPES)[number];

// A value a play asks for when it is pressed; play_run checks the same rules.
export interface PlayInput {
  name: string;
  type: PlayInputType;
  required?: boolean;
  default?: string;
  options?: string[];
}

// A press's starting values: each input's default, and a yes-or-no input without one starts as no.
export const initialInputValues = (inputs: PlayInput[]): Record<string, string> =>
  Object.fromEntries(
    inputs.map((input) => [input.name, input.default ?? (input.type === "boolean" ? "false" : "")]),
  );

// The first required input still empty, which keeps the run from starting.
export const missingInput = (inputs: PlayInput[], values: Record<string, string>) =>
  inputs.find((input) => input.required && (values[input.name] ?? "").trim() === "");

// Mirrors internal/plays.RunHealth: what the runs this person can see say about a play. last_run is null until it has run.
export interface PlayRunHealth {
  last_run: { state: TrailState; started_at: string } | null;
  runs_7d: number;
  failed_7d: number;
  waiting: number;
  running: number;
}

export const needAnswers = (n: number) => (n === 1 ? "1 needs an answer" : `${n} need answers`);

const plural = (n: number, one: string, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;

export interface HealthFigure {
  state?: "running" | "waiting" | "failed";
  text: string;
}

// What the play's runs say, busiest first; each app adds "last … ago" in its own clock only while nothing runs, where it would be that run's own start.
export const healthFigures = (health: PlayRunHealth): HealthFigure[] => {
  const figures: HealthFigure[] = [];
  if (health.running > 0) figures.push({ state: "running", text: `${health.running} running` });
  if (health.waiting > 0) figures.push({ state: "waiting", text: needAnswers(health.waiting) });
  if (health.failed_7d > 0) {
    figures.push({ ...(health.last_run?.state === "failed" && { state: "failed" as const }), text: `${health.failed_7d} failed this week` });
  }
  figures.push({ text: `${plural(health.runs_7d, "run")} this week` });
  return figures;
};

// The Nexul tools a play's runs are served; a narrowed run reaches Nexul on a token of its own (ADR 0228).
export const PLAY_TOOLSETS = ["full", "read_only", "tickets_docs"] as const;
export type PlayToolset = (typeof PLAY_TOOLSETS)[number];

export const PLAY_TOOLSET_LABELS: Record<PlayToolset, string> = {
  full: "Every tool",
  read_only: "Read only",
  tickets_docs: "Tickets and docs",
};

export const PLAY_TOOLSET_HINTS: Record<PlayToolset, string> = {
  full: "Its runs get every Nexul tool",
  read_only: "Its runs read anything and change nothing in Nexul",
  tickets_docs: "Its runs change tickets, docs and messages, propose memories and post pull request reviews; they read projects and pull requests",
};

export const OWN_TOKEN_LINE = "On a token of its own, revoked when the run ends";
