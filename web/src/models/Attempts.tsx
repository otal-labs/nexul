import type { SettingsStatusTone } from "@/components/settings/SettingsStatus";

export const MAX_ATTEMPTS = 3;

export interface AttemptPR {
  owner: string;
  repo: string;
  number: number;
}

// One run of a press of several attempts: its run's state, its queued run's while it has none, "" before its turn.
export interface Attempt {
  number: number;
  branch: string;
  state: string;
  reason?: string;
  trail_id?: string;
  started_at?: string;
  ended_at?: string;
  archived?: boolean;
  pull_request?: AttemptPR;
}

// Mirrors plays.Attempts: one press that asked for several attempts at a ticket, one of which its person keeps (ADR 0402).
export interface Attempts {
  id: string;
  ticket_id: string;
  play_label: string;
  person_id: string;
  wanted: number;
  created_at: string;
  kept_trail_id: string;
  // Whether another attempt may still start: not once one was kept, stopped, cancelled or refused.
  open: boolean;
  attempts: Attempt[];
  notice?: string;
}

const STATE: Record<string, { tone: SettingsStatusTone; text: string }> = {
  queued: { tone: "muted", text: "Queued" },
  dispatching: { tone: "info", text: "Starting" },
  starting: { tone: "info", text: "Starting" },
  running: { tone: "info", text: "Running" },
  waiting: { tone: "warning", text: "Waiting for an answer" },
  done: { tone: "success", text: "Done" },
  failed: { tone: "destructive", text: "Failed" },
  interrupted: { tone: "muted", text: "Stopped" },
  cancelled: { tone: "muted", text: "Cancelled" },
  skipped: { tone: "muted", text: "Skipped" },
  didnt_run: { tone: "destructive", text: "Didn't run" },
};

// An attempt without a state has not had its turn, and may never get one.
export const attemptState = (attempt: Attempt, press: Attempts): { tone: SettingsStatusTone; text: string } => {
  return STATE[attempt.state] ?? { tone: "muted", text: press.open ? "Next" : "Not started" };
};

export const canKeep = (attempt: Attempt) => !!attempt.trail_id && ["done", "failed", "interrupted"].includes(attempt.state);
