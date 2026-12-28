import { z } from "zod";

import type { OutsideCall } from "@nexul/client-core/mcpServers";
import type { PlayToolset } from "@nexul/client-core/plays";
import type { TokenUsage } from "@nexul/client-core/tokenUsage";
import type { TrailState } from "@nexul/client-core/trail";

import type { OptionSetting, PassOver } from "@/models/Pairing";
import type { PlayType } from "@/models/Play";
import type { HarnessQuestion, QuestionAnswer } from "@/models/Question";

// A target's runs come newest first, so a play's latest run is its first one in the list.
export const latestRunOf = (trails: Trail[] | undefined, playId: string): Trail | undefined => trails?.find((t) => t.play_id === playId);

// Mirrors internal/plays.TrailQuestion: the question a run stopped on, with its answer beside it once given.
export interface TrailQuestion extends HarnessQuestion {
  answer?: QuestionAnswer;
  // The teammate who typed the answer; absent for the starter's and for a picked option.
  answerer_id?: string;
  asked_at: string;
  // The computer an answered run waits for.
  waits_for?: string;
}

// Mirrors internal/harness.ActivityKind plus plays.ActivityNote: what one transcript step is; a note is the
// runner's own line (a skipped move, a stop), not harness activity, and a user_message is one the starter wrote in
// the harness itself, its tool naming the harness, and reasoning is the Agent's summary of its own thinking.
export const ACTIVITY_KINDS = ["tool_call", "tool_result", "text", "question", "other", "note", "user_message", "reasoning"] as const;
export type ActivityKind = (typeof ACTIVITY_KINDS)[number];

// Mirrors internal/plays.ActivityEntry, one step of a trail's transcript; detail is JSON ({input, result}) or plain text.
export interface ActivityEntry {
  kind: ActivityKind;
  call_id?: string;
  tool?: string;
  summary: string;
  detail?: string;
  at: string;
}

// Mirrors internal/plays.FoundMemory: a memory a run read by itself, by its title now or, once deleted, the one it had.
export interface FoundMemory {
  id: string;
  title: string;
  deleted: boolean;
}

// Mirrors internal/plays.Trail, the persisted record of one play run.
export interface Trail {
  id: string;
  workspace_id: string;
  play_id: string;
  play_label: string;
  target_type: PlayType;
  target_id: string;
  project_id: string;
  conversation_id: string;
  starter_id: string;
  via: "web" | "mcp" | "automation" | "mention";
  selected_memory_ids: string[];
  custom_instructions: string;
  // The run's values for its play's inputs, defaults filled in; absent when the play asks for none.
  inputs?: Record<string, string>;
  computer_id: string;
  provider: string;
  model: string;
  harness_session_id: string;
  state: TrailState;
  started_at: string;
  ended_at: string | null;
  last_error: string;
  // Mirrors plays.Trail.FailureReason: the harness refusal's reason (pairing's NotConfiguredReason), "" otherwise.
  failure_reason: string;
  // What a start tells the person who pressed it, such as a tripped loop breaker; only on the trail a start returns.
  notice?: string;
  // The computers it could not land on, before the one it ran on or when it ran on none (ADR 0165); its starter alone gets them.
  passed_over?: PassOver[];
  reply_message_id: string;
  activity: ActivityEntry[];
  question?: TrailQuestion | null;
  // The play instructions version the run started with; absent on runs from before history.
  instructions_version?: number;
  // The memories it read that it wasn't told to, in read order; sent on one trail to a reader of its project's memories.
  found_memories?: FoundMemory[];
  // The calls it made to outside MCP servers, oldest first; sent on one trail.
  outside_calls?: OutsideCall[];
  // The play's Nexul tools when it started; absent from an older server, whose runs got every tool.
  toolset?: PlayToolset;
  // How many secrets its saved steps hide, counted from their placeholders; absent when none.
  masked?: number;
  // Every token up to the ended run's last reply; absent when its agent didn't count all of them.
  usage?: TokenUsage;
  // Whether its starter lets teammates steer it while it runs (ADR 0273); absent from an older server.
  teammates_steer?: boolean;
}

// Mirrors internal/plays.RunFrame, the live-hub payload on topic play.run.
export interface RunFrame {
  trail_id: string;
  play_id: string;
  target_type: PlayType;
  target_id: string;
  state: TrailState;
  activity: ActivityEntry | null;
  // An earlier step a call that ended out of order just replaced; activity is still the newest.
  changed?: ActivityEntry;
  question?: TrailQuestion | null;
  ended_at: string | null;
  last_error: string;
  teammates_steer?: boolean;
}

// Where a run frame's run sits, for the followers whose views are keyed by project or workspace.
export interface RunPlace {
  project_id: string;
  workspace_id: string;
}

// What the caller last picked for one play in one project, read from their latest trail. An empty
// computer_id means never run; the pre-selection falls back to the resolved target instead.
export interface LatestChoices {
  memory_ids: string[];
  computer_id: string;
  provider: string;
  model: string;
  model_options?: OptionSetting[];
}

export interface RunPlayInput {
  target_type: PlayType;
  target_id: string;
  memory_ids: string[];
  custom_instructions: string;
  // Sent when the person picks where this run goes; the server remembers the T3 project as the project's checkout on
  // that computer (ADR 0165). Left out, the run goes to their first ready computer.
  computer_id?: string;
  harness_project_id?: string;
  provider: string;
  model: string;
  model_options: OptionSetting[];
  // A stack run's deploy to diagnose; the run is handed its log.
  deploy_id?: string;
  // Values for the play's inputs by name, as text; the server checks each against its type.
  inputs?: Record<string, string>;
}

// What Continue sends an ended run's own harness thread; the play's instructions never go again (ADR 0128).
export const ContinueTrailFormSchema = z.object({
  message: z.string().trim().min(1, "Write what the agent should do next"),
});

export type ContinueTrailFormData = z.infer<typeof ContinueTrailFormSchema>;

// Mirrors plays.maxSteerRunes: a steer reaches the run's prompt whole.
export const SteerTrailFormSchema = z.object({
  message: z.string().trim().min(1, "Write what the agent should know").max(4000, "Keep it under 4,000 characters"),
});

export type SteerTrailFormData = z.infer<typeof SteerTrailFormSchema>;

// Mirrors plays.MemoryReadOf without the id: a finished, unfailed memory_get step under any harness's prefix for the tool.
export const isMemoryRead = (step: ActivityEntry): boolean =>
  step.kind === "tool_result" && !step.summary.endsWith(" · failed") && /(^|[^\p{L}\p{N}])memory_get$/u.test(step.tool ?? "");
