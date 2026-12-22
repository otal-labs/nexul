export type GoalPieceState = "" | "queued" | "running" | "waiting" | "failed" | "done";

export interface GoalApproval {
  goal_id: string;
  play_id: string;
  max_parallel: number;
  approved_by: string;
  approved_at: string;
}

export interface GoalPiece {
  ticket_id: string;
  state: GoalPieceState;
  // Who agreed to run it next, on their own computer; empty while nobody has.
  agreed_by: string;
  developer: string;
  trail_id?: string;
  queue_item_id?: string;
  reason?: string;
  // The pieces it waits on whose run failed or stands on a question.
  paused_by?: string[];
  blocked: boolean;
  ticket_done: boolean;
}

export interface GoalRuns {
  approval: GoalApproval | null;
  opted_in: boolean;
  pieces: GoalPiece[];
}

export interface GoalApprovalRequest {
  play_id: string;
  max_parallel: number;
  mine: boolean;
}

export const MAX_GOAL_PARALLEL = 10;
