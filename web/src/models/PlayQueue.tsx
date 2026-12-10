import type { PassOver } from "@/models/Pairing";
import type { PlayType } from "@/models/Play";

export type PlayQueueStatus = "queued" | "dispatching" | "started" | "skipped" | "didnt_run" | "cancelled";

// Mirrors internal/plays.QueueItem: an auto play's match, or an automation's runPlay call, waiting on its person or decided.
export interface PlayQueueItem {
  id: string;
  workspace_id: string;
  project_id: string;
  target_type: PlayType;
  target_id: string;
  play_id: string;
  play_label: string;
  // Empty for a run an automation queued, which names automation_id instead.
  auto_play_id: string;
  automation_id: string;
  person_id: string;
  run_on: "developer" | "tester" | "causer" | "person";
  moment: string;
  priority: "high" | "normal" | "low";
  status: PlayQueueStatus;
  // While queued: ticket busy, paused, why none of its person's computers can take it (unpaired, expired_token,
  // setup_required, offline, no_computer_ready), or "" until first tried; once decided, why.
  reason: string;
  trail_id: string;
  via: "web" | "mcp" | "automation" | "mention";
  queued_at: string;
  decided_at: string | null;
  not_before: string;
  // For a stack moment, the service that went down or came back and its outage; "" otherwise.
  service: string;
  outage_id: string;
  // Absent from a server older than the deploy-failed moment.
  deploy_id?: string;
  // While queued, to its person alone: each of their computers and why it can't take the run.
  waiting_on?: PassOver[];
}

// Mirrors internal/plays.Breaker: one play's loop breaker on one target; tripped, its automatic runs there stop until reset.
export interface PlayBreaker {
  id: string;
  workspace_id: string;
  project_id: string;
  play_id: string;
  play_label: string;
  target_type: PlayType;
  target_id: string;
  tripped: boolean;
  reason: string;
  tripped_at: string;
  reset_by: string;
  reset_at: string | null;
}

// Mirrors internal/plays.Queue: a ticket's, doc's or stack's auto runs, newest first, and its tripped loop breakers.
export interface PlayQueue {
  items: PlayQueueItem[];
  breakers: PlayBreaker[];
}
