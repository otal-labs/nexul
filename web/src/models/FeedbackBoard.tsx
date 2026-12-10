import { z } from "zod";

import type { SettingsStatusTone } from "@/components/settings/SettingsStatus";

export type RequestState = "open" | "planned" | "progress" | "shipped";

export interface FeedbackBoard {
  project_id: string;
  title: string;
  public: boolean;
  url?: string;
  updated_at: string;
}

export interface FeedbackRequest {
  id: string;
  title: string;
  body: string;
  votes: number;
  comments: number;
  state: RequestState;
  ticket_id?: string;
  archived: boolean;
  created_at: string;
}

export interface FeedbackBoardView {
  board: FeedbackBoard | null;
  requests: FeedbackRequest[];
}

export const requestStateLabel: Record<RequestState, string> = { open: "Open", planned: "Planned", progress: "In progress", shipped: "Shipped" };
export const requestStateTone: Record<RequestState, SettingsStatusTone> = { open: "muted", planned: "info", progress: "warning", shipped: "success" };

export const FeedbackBoardFormSchema = z.object({
  public: z.boolean(),
  title: z.string().trim().min(1, "Give the board a title").max(80, "At most 80 characters"),
});

export type FeedbackBoardFormData = z.infer<typeof FeedbackBoardFormSchema>;

export const feedbackBoardValues = (view: FeedbackBoardView): FeedbackBoardFormData => ({
  public: view.board?.public ?? false,
  title: view.board?.title ?? "",
});
