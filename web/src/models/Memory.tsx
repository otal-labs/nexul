import { z } from "zod";

import { emptyDocJson } from "@/utils/emptyDocJson";

export interface Memory {
  id: string;
  workspace_id: string;
  project_id: string;
  /** "" for an ordinary memory; "interview" or "decisions_log" for one of a project's two special memories. */
  kind: string;
  title: string;
  when_to_use: string;
  body: string;
  always_included: boolean;
  /** Read when a play run ends, to conclude it. */
  footer: boolean;
  version: number;
  created_by: string;
  created_at: string;
  updated_by: string;
  updated_at: string;
  /** When a play run last read it with memory_get; null while none has. */
  last_read_at: string | null;
  /** "draft" until a person publishes it; agents read only the published copy. */
  state: "draft" | "published";
  /** The saved text is ahead of the copy agents read, so it waits for someone to publish it. */
  unpublished_changes: boolean;
  /** The version agents read; 0 while it was never published. */
  published_version: number;
}

export const CreateMemoryFormSchema = z.object({
  project_id: z.string().min(1, "A project is required"),
  title: z.string().min(1, "Title is required"),
  when_to_use: z.string(),
  always_included: z.boolean(),
});

export type CreateMemoryFormData = z.infer<typeof CreateMemoryFormSchema>;

export const emptyCreateMemoryForm = (): CreateMemoryFormData => ({
  project_id: "",
  title: "",
  when_to_use: "",
  always_included: false,
});

export const INTERVIEW_KIND = "interview";

// Mirrors memories.MaxInterviewChars; the server refuses a save over it.
export const MAX_INTERVIEW_CHARS = 8000;

export const isInterviewMemory = (memory: Memory): boolean => memory.kind === INTERVIEW_KIND;

// A run creates the interview memory empty before it writes anything, so only one with a body counts as written.
export const isWrittenInterview = (memory: Memory, projectId: string): boolean =>
  isInterviewMemory(memory) && memory.project_id === projectId && memory.body.trim() !== "" && memory.body !== emptyDocJson;

export const hasInterview = (memories: Memory[], projectId: string): boolean => memories.some((memory) => isWrittenInterview(memory, projectId));

export const DECISIONS_LOG_KIND = "decisions_log";

export const isDecisionsLogMemory = (memory: Memory): boolean => memory.kind === DECISIONS_LOG_KIND;
