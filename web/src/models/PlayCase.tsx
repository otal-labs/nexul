import { z } from "zod";

export type CaseRunState = "queued" | "running" | "checking" | "stopping" | "passed" | "failed" | "error" | "stopped";

export interface CaseRun {
  id: string;
  version: number;
  person_id: string;
  computer: string;
  // The commit the run started from.
  started_from: string;
  model: string;
  state: CaseRunState;
  exit_code: number | null;
  // Empty, like the output, for anyone but whoever ran it.
  error: string;
  output: string;
  created_at: string;
  ended_at: string | null;
}

export interface PlayCase {
  id: string;
  play_id: string;
  project_id: string;
  ticket_id: string;
  ticket_key: string;
  title: string;
  check: string;
  base_commit: string;
  created_at: string;
  archived_at: string | null;
  // The newest run of each of the two versions run last, the older version first.
  runs: CaseRun[];
}

// One case with everything its agent is given beside the play's text; a press sends shown back, so nothing unread runs.
export interface PlayCaseDetail extends PlayCase {
  handed: {
    body: string;
    stranger: boolean;
    custom_instructions: string;
    told_by: string;
    inputs: Record<string, string>;
    memories: string[];
  };
  shown: string;
}

export interface PlayCasePage {
  items: PlayCase[];
  total: number;
}

export const isCaseRunOpen = (run: CaseRun) => run.ended_at === null;

const RUN_WORDS: Record<CaseRunState, string> = {
  queued: "Queued",
  running: "Agent running",
  checking: "Checking",
  stopping: "Stopping",
  passed: "Passed",
  failed: "Failed",
  error: "No result",
  stopped: "Stopped",
};

export const caseRunWord = (state: CaseRunState) => RUN_WORDS[state];

export const caseRunTone = (state: CaseRunState) => {
  if (state === "passed") return "success" as const;
  if (state === "failed") return "destructive" as const;
  return state === "queued" || state === "stopped" ? ("muted" as const) : ("warning" as const);
};

export const SaveCaseFormSchema = z.object({
  check: z.string().trim().min(1, "A test command is required"),
  base_commit: z.string().trim().regex(/^([0-9a-fA-F]{7,64})?$/, "A commit's hash, at least 7 characters"),
});

export type SaveCaseFormData = z.infer<typeof SaveCaseFormSchema>;
