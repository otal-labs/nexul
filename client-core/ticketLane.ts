import { repoLinks, type GitHost } from "./gitHosts";
import { claimTitle, type TicketClaim } from "./ticketClaim";

// Where one of the viewer's open tickets stands, derived by the server on every read (ADR 0241).
export type Lane = "needs_you" | "working" | "in_review" | "ready_to_merge";

export const LANES: Lane[] = ["needs_you", "working", "in_review", "ready_to_merge"];

export const laneLabel: Record<Lane, string> = {
  needs_you: "Needs you",
  working: "Working",
  in_review: "In review",
  ready_to_merge: "Ready to merge",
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

export interface LaneReasonFields {
  reason: LaneReason;
  trail_state?: string;
  // The claim a claimed or lapsed row is about, so the row names whose lease it is and until when.
  claim?: TicketClaim | undefined;
}

// Why the row is in its lane, before the pull request it names.
export const laneWhy = ({ reason, trail_state: trailState, claim }: LaneReasonFields): string => {
  switch (reason) {
    case "question":
      return "A play waits on your answer";
    case "run":
      return trailState === "waiting" ? "A play waits on its starter's answer" : "A play is running";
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
      return claim ? claimTitle(claim) : "You hold its claim";
    case "claim_lapsed":
      // The reason, not an until the sweep hasn't cleared yet, says it lapsed.
      return claim ? claimTitle({ by: claim.by }) : "Your claim lapsed unrenewed";
    case "review":
      return "In a review column";
  }
};

export const pullRequestURL = (pr: LanePR, hosts: GitHost[] = []) => repoLinks(pr, hosts).pull(pr.number);

// The status hue of each lane's dot: waiting on the viewer, live, idle, good to go; both apps' styles scan this file.
export const laneDot: Record<Lane, string> = {
  needs_you: "bg-warning-mark",
  working: "bg-info",
  in_review: "bg-muted-foreground",
  ready_to_merge: "bg-success",
};

// The lane toggle's words; Ready to merge is the one too long for a narrow pane.
export const laneShort: Record<Lane, string> = { needs_you: "Needs you", working: "Working", in_review: "In review", ready_to_merge: "To merge" };

export const laneEmptyLine: Record<Lane, string> = {
  needs_you: "Nothing needs you.",
  working: "Nothing of yours is running.",
  in_review: "Nothing of yours is in review.",
  ready_to_merge: "Nothing of yours is ready to merge.",
};

// One row of a lane, over the ticket fields each app reads.
export interface LaneItem<T> {
  ticket: T;
  lane: Lane;
  reason: LaneReason;
  trail_id?: string;
  trail_state?: string;
  pr?: LanePR;
}

export interface LanePage<T> {
  items: LaneItem<T>[];
  total: number;
  counts: Record<Lane, number>;
}
