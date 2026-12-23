import { z } from "zod";

export type CallNotesStanding = "unseen" | "waiting" | "included" | "left_out";

export interface RunningCallNotes {
  transcript_id: string;
  started_by: string;
  started_by_name: string;
  started_at: string;
  // The host the sound goes to.
  sent_to: string;
  // Who reads the transcript: the meeting's people, or everyone who can open the conversation.
  readers: "meeting" | "conversation";
  // The agent of whoever switched notes on gets the transcript, which the notice has to say.
  summary_agent: boolean;
  standing: CallNotesStanding;
}

export interface CallNotesState {
  // The Owner has set where speech becomes text.
  available: boolean;
  running: RunningCallNotes | null;
  // Answers an opt-out alone: people had changed a summary in the call notes, so it may still hold what they said.
  may_remain?: boolean;
}

export interface Transcript {
  id: string;
  conversation_id: string;
  meeting_id?: string;
  sent_to: string;
  started_by: string;
  started_at: string;
  ended_at?: string;
  ready_at?: string;
  end_reason?: "switched_off" | "call_over" | "speech_unavailable" | "speech_changed" | "restart" | "connection_lost";
  left_out: number;
  missed: number;
  summary_agent: boolean;
  summary?: CallSummary;
}

export interface CallSummary {
  // cleared: somebody it was written from left themselves out.
  state: "writing" | "done" | "failed" | "cleared";
  // The last one that worked, also while another is being written.
  text?: string;
  // Why it failed, sent only to the person whose computer wrote it.
  error?: string;
  // The meeting's call notes may still hold words of somebody who left themselves out, in a summary people had changed.
  may_remain?: boolean;
  by: string;
  at: string;
}

export interface TranscriptLine {
  id: string;
  user_id: string;
  name: string;
  spoken_at: string;
  text: string;
}

export interface TranscriptReading extends Transcript {
  lines: TranscriptLine[];
  total: number;
  can_delete: boolean;
  can_summarise: boolean;
}

export const readersOf = (readers: RunningCallNotes["readers"]): string =>
  readers === "meeting" ? "the people invited to this meeting" : "everyone who can open this conversation";

export const standingText: Record<CallNotesStanding, string> = {
  unseen: "Nothing you say is sent for the first 15 seconds.",
  waiting: "Nothing you say is sent for the first 15 seconds.",
  included: "You are included.",
  left_out: "You are left out for the rest of this call.",
};

const people = (n: number) => (n === 1 ? "1 person was" : `${n} people were`);

export const keptUntil = (t: Transcript, days: number): number => Date.parse(t.started_at) + days * 86_400_000;

// A summary outlives the words it was written from.
export const emptyTranscript = (t: Transcript, days: number): string =>
  Date.now() > keptUntil(t, days) ? `What was said was deleted after ${days} days.` : "Nothing has been written down.";

// What a reader has to know is missing before they trust the text.
export const transcriptGaps = (t: Transcript): string[] =>
  [
    t.left_out > 0 && `${people(t.left_out)} in the call without being written down.`,
    t.missed > 0 && `${t.missed} ${t.missed === 1 ? "part" : "parts"} could not be turned into text.`,
    t.end_reason === "speech_unavailable" && "Notes stopped early: the speech service did not answer.",
    t.end_reason === "speech_changed" && "Notes stopped early: the Owner changed the speech service.",
    t.end_reason === "connection_lost" && "Notes stopped early: Nexul lost its connection to the call, which may have gone on.",
    t.end_reason === "restart" && "Notes stopped early: Nexul restarted.",
  ].filter((line) => line !== false);

export const SummaryDocFormSchema = z.object({
  title: z.string().trim().min(1, "Title is required").max(200),
  project_id: z.string().min(1, "A project is required"),
});
export type SummaryDocFormData = z.infer<typeof SummaryDocFormSchema>;
