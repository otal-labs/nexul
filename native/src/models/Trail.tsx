import type { AgentStep } from "@nexul/client-core/agentSteps";
import type { PlayToolset } from "@nexul/client-core/plays";
import type { AnswerValue, QuestionItem } from "@nexul/client-core/question";
import type { TokenUsage } from "@nexul/client-core/tokenUsage";
import type { TrailState } from "@nexul/client-core/trail";

import type { PlayType } from "@/models/Play";

// Mirrors internal/plays.TrailQuestion: the question a run stopped on, with its answer beside it once given.
export interface TrailQuestion {
  request_id: string;
  questions: QuestionItem[];
  answer?: { answers: Record<string, AnswerValue> };
  asked_at: string;
  // The computer an answered run waits for.
  waits_for?: string;
}

// Mirrors internal/plays.Trail, the persisted record of one play run, as the phone reads it.
export interface Trail {
  id: string;
  // What the starter is told as the run starts, such as a tripped loop breaker; only on the start's answer.
  notice?: string;
  workspace_id: string;
  play_id: string;
  play_label: string;
  target_type: PlayType;
  target_id: string;
  project_id: string;
  starter_id: string;
  custom_instructions: string;
  state: TrailState;
  started_at: string;
  ended_at: string | null;
  last_error: string;
  activity: AgentStep[];
  question?: TrailQuestion | null;
  // The values the run was started with, by input name; absent when the play asks for none.
  inputs?: Record<string, string>;
  // Whether its starter lets teammates steer it while it runs (ADR 0273); absent from an older server.
  teammates_steer?: boolean;
  // The play's toolset when the run started; absent from an older server, which served every tool.
  toolset?: PlayToolset;
  // How many secrets its saved steps had hidden; absent from an older server, or when none were.
  masked?: number;
  // Every token up to the ended run's last reply; absent when its agent didn't count all of them.
  usage?: TokenUsage;
}

// Mirrors internal/plays.PlayRun: a run on a play's runs list with what it ran on, and the auto play that started it.
export interface PlayRun extends Trail {
  target_key: string;
  target_title: string;
  auto_play_id: string;
}

export interface PlayRunsPage {
  items: PlayRun[];
  total: number;
}

// Mirrors internal/plays.RunFrame, the live hub's play.run payload: the run's state and its newest step.
export interface RunFrame {
  trail_id: string;
  play_id: string;
  target_type: PlayType;
  target_id: string;
  state: TrailState;
  activity: AgentStep | null;
  // An earlier step a call that ended out of order just replaced; activity is still the newest.
  changed?: AgentStep;
  question: TrailQuestion | null;
  ended_at: string | null;
  last_error: string;
  starter_id: string;
  // Absent from an older server.
  teammates_steer?: boolean;
  usage?: TokenUsage;
  project_id: string;
  workspace_id: string;
}

// Android shows three actions on a notification; a question needing more, or typed words, is answered on its card.
const MAX_BUTTONS = 3;

// One single-choice question with one to three options is answered by one tap, on its notice and on its card.
export const buttonQuestion = (trail: Pick<Trail, "question">): QuestionItem | null => {
  const items = trail.question?.questions ?? [];
  const item = items[0];
  if (items.length !== 1 || !item || item.multi_select) return null;
  if (item.options.length === 0 || item.options.length > MAX_BUTTONS) return null;
  return item;
};

// The frame's fields that move a run, laid over a cached copy; its newest step joins the steps the copy holds.
export const applyRunFrame = <T extends Trail>(trail: T, frame: RunFrame, steps: AgentStep[]): T => ({
  ...trail,
  state: frame.state,
  question: frame.question,
  ended_at: frame.ended_at,
  last_error: frame.last_error,
  teammates_steer: frame.teammates_steer ?? trail.teammates_steer,
  usage: frame.usage,
  activity: steps,
});
