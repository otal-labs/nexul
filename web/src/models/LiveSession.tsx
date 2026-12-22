import type { SettingsStatusTone } from "@/components/settings/SettingsStatus";

export type SessionState = "working" | "waiting" | "background";

// Mirrors pairing.LiveSession: one agent session going on now, started from Nexul or in T3 Code itself.
export interface LiveSession {
  id: string;
  title: string;
  // The title of the T3 project it runs in.
  project?: string;
  branch?: string;
  state: SessionState;
  since?: string;
}

// The live sessions on one of the reader's own computers; unread says why they aren't known.
export interface ComputerSessions {
  computer_id: string;
  name: string;
  unread?: string;
  sessions: LiveSession[];
}

export const SESSION_STATE: Record<SessionState, { tone: SettingsStatusTone; text: string }> = {
  working: { tone: "success", text: "Working" },
  waiting: { tone: "warning", text: "Waiting for you" },
  background: { tone: "info", text: "Background work" },
};
