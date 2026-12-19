import { z } from "zod";

import type { ReleaseState } from "@nexul/client-core/releases";

import type { PRLink } from "@/models/Ticket";

// A project's named group of tickets (internal/tickets/releases.go); date is YYYY-MM-DD or "".
export interface Release {
  id: string;
  project_id: string;
  name: string;
  date: string;
  state: ReleaseState;
  notes_doc_id: string;
  archived: boolean;
  created_by: string;
  created_at: string;
  updated_at: string;
}

// A release just listed into a doc, with how many tickets were left out because not every reader of the doc may open them.
export interface ListedRelease extends Release {
  left_out: number;
  message?: string;
}

// One ticket of a release, without its body, as GET /api/releases/{id}/tickets lists it.
export interface ReleaseEntry {
  id: string;
  project_id: string;
  number: number;
  title: string;
  // The ticket's status column id.
  status: string;
  developer: string;
  finished_at?: string;
  pull_requests: PRLink[];
}

export interface Page<T> {
  items: T[];
  total: number;
}

export const releasePath = (token: string, releaseId: string): string => `/releases/${token}/${releaseId}`;

export const ReleaseFormSchema = z.object({
  name: z.string().trim().min(1, "A release needs a name").max(80, "At most 80 characters"),
  date: z.string(),
});

export type ReleaseFormData = z.infer<typeof ReleaseFormSchema>;
