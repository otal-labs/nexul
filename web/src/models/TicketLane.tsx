import type { TicketRow } from "@/models/Ticket";

// Where one of the viewer's open tickets stands, derived by the server on every read (ADR 0241).
export type Lane = "needs_you" | "working" | "in_review" | "ready_to_merge";

export const LANES: Lane[] = ["needs_you", "working", "in_review", "ready_to_merge"];

export const laneLabel: Record<Lane, string> = {
  needs_you: "Needs you",
  working: "Working",
  in_review: "In review",
  ready_to_merge: "Ready to merge",
};

// The status hue of each lane's dot: waiting on the viewer, live, idle, good to go.
export const laneDot: Record<Lane, string> = {
  needs_you: "bg-warning-mark",
  working: "bg-info",
  in_review: "bg-muted-foreground",
  ready_to_merge: "bg-success",
};

export type LaneReason =
  | "question"
  | "run"
  | "to_test"
  | "changes_requested"
  | "checks_failing"
  | "checks_pending"
  | "approved"
  | "pr_open"
  | "claimed"
  | "claim_lapsed"
  | "review";

export interface LanePR {
  owner: string;
  repo: string;
  number: number;
}

export interface LaneItem {
  ticket: TicketRow;
  lane: Lane;
  reason: LaneReason;
  trail_id?: string;
  trail_state?: string;
  pr?: LanePR;
}

export interface LanePage {
  items: LaneItem[];
  total: number;
  counts: Record<Lane, number>;
}

// Why the row is in its lane, before the pull request it names.
export const laneWhy = (item: Pick<LaneItem, "reason" | "trail_state">): string => {
  switch (item.reason) {
    case "question":
      return "A play waits on your answer";
    case "run":
      return item.trail_state === "waiting" ? "A play waits on its starter's answer" : "A play is running";
    case "to_test":
      return "Yours to test";
    case "changes_requested":
      return "Changes requested on";
    case "checks_failing":
      return "Checks failing on";
    case "checks_pending":
      return "Checks running on";
    case "approved":
      return "Approved on";
    case "pr_open":
      return "Waiting on review of";
    case "claimed":
      return "You hold its claim";
    case "claim_lapsed":
      return "Your claim lapsed unrenewed";
    case "review":
      return "In a review column";
  }
};

export const pullRequestURL = (pr: LanePR) => `https://github.com/${pr.owner}/${pr.repo}/pull/${pr.number}`;
