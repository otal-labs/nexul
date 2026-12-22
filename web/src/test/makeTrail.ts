import type { Trail } from "@/models/Trail";

// One play run on ticket t-1, started by u-1 and still going; a test names the fields it is about.
export const makeTrail = (fields: Partial<Trail> = {}): Trail => ({
  id: "tr-1",
  workspace_id: "ws-1",
  play_id: "play-1",
  play_label: "Fix with AI",
  target_type: "ticket",
  target_id: "t-1",
  project_id: "p-1",
  conversation_id: "c-1",
  starter_id: "u-1",
  via: "web",
  selected_memory_ids: [],
  custom_instructions: "",
  computer_id: "",
  provider: "",
  model: "",
  harness_session_id: "",
  state: "running",
  started_at: "2026-09-17T10:00:00Z",
  ended_at: null,
  last_error: "",
  failure_reason: "",
  reply_message_id: "",
  activity: [],
  ...fields,
});
