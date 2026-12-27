// GET /api/projects/{id}/feedback-board: a project's public board and its requests; url is set only while it's public.
export type RequestState = "open" | "planned" | "progress" | "shipped";

export interface FeedbackBoard {
  project_id: string;
  title: string;
  public: boolean;
  // Visitors may sign in with a mailed link, and signed-in ones are mailed when a request of theirs ships.
  sign_in?: boolean;
  ship_mail?: boolean;
  // How many days archived requests and unsigned visitors' ids are kept; 0 is for good.
  keep_days?: number;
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
  // Whether the two mail switches can be turned on: the instance's mail is on and its address is set.
  mail_ready?: boolean;
}

export type RequestTone = "muted" | "info" | "warning" | "success";

export const requestStateLabel: Record<RequestState, string> = { open: "Open", planned: "Planned", progress: "In progress", shipped: "Shipped" };
export const requestStateTone: Record<RequestState, RequestTone> = { open: "muted", planned: "info", progress: "warning", shipped: "success" };

export const FEEDBACK_BOARD_MAX_TITLE = 80;

export const FEEDBACK_BOARD_LEAD = "A public page where anyone posts requests, votes and comments, without an account. You promote a request to a ticket.";

export const FEEDBACK_BOARD_PUBLIC_HINT =
  "Anyone with the address reads it and posts. Turned off, the address stops working at once; on again, it gets a new one.";

export const FEEDBACK_BOARD_TITLE_HINT = "The board's heading, such as your product's name.";

export const FEEDBACK_BOARD_SIGN_IN_HINT =
  "Lets a visitor sign in with a link in their mail, so their votes count once for their address. Nexul stores the address encrypted and shows it to nobody but them. Turned off, every stored address is deleted.";

export const FEEDBACK_BOARD_SHIP_MAIL_HINT = "Mails everyone who posted or voted on a request while signed in, once, when its ticket is done. Each mail has a link that stops them.";

// The server gives a new board the same 90 days when none are sent.
export const FEEDBACK_BOARD_NEW_KEEP_DAYS = 90;
export const FEEDBACK_BOARD_KEEP_DAYS = [30, 90, 180, 365, 0];
export const keepDaysLabel = (days: number) => (days === 0 ? "For good" : days === 365 ? "1 year" : `${days} days`);

export const FEEDBACK_BOARD_KEEP_HINT =
  "An archived request is deleted this long after you archive it, with its votes and comments. What ties an older post to a visitor who didn't sign in goes too; the vote still counts.";

export const FEEDBACK_BOARD_MAIL_OFF = "Needs the instance's mail turned on, under Settings, Connectors, Email, and its address set.";

export const FEEDBACK_REQUESTS_LEAD = "Most voted first; archived ones last and off the public board.";

export const FEEDBACK_BOARD_PROXY_WARNING = {
  title: "Set the trusted proxies first",
  body: "This instance sits behind a proxy whose forwarded addresses it doesn't trust, so every visitor shares one address and the board's daily limits. Set NEXUL_TRUSTED_PROXIES to its address before you switch it on.",
};
