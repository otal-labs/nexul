// GET /api/projects/{id}/feedback-board: a project's public board and its requests; url is set only while it's public.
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

export type RequestTone = "muted" | "info" | "warning" | "success";

export const requestStateLabel: Record<RequestState, string> = { open: "Open", planned: "Planned", progress: "In progress", shipped: "Shipped" };
export const requestStateTone: Record<RequestState, RequestTone> = { open: "muted", planned: "info", progress: "warning", shipped: "success" };

export const FEEDBACK_BOARD_MAX_TITLE = 80;

export const FEEDBACK_BOARD_LEAD = "A public page where anyone posts requests, votes and comments, without signing in. You promote a request to a ticket.";

export const FEEDBACK_BOARD_PUBLIC_HINT =
  "Anyone with the address reads it and posts. Turned off, the address stops working at once; on again, it gets a new one.";

export const FEEDBACK_BOARD_TITLE_HINT = "The board's heading, such as your product's name.";

export const FEEDBACK_REQUESTS_LEAD = "Most voted first; archived ones last and off the public board.";

export const FEEDBACK_BOARD_PROXY_WARNING = {
  title: "Set the trusted proxies first",
  body: "This instance sits behind a proxy whose forwarded addresses it doesn't trust, so every visitor shares one address and the board's daily limits. Set NEXUL_TRUSTED_PROXIES to its address before you switch it on.",
};
