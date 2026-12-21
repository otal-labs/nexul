import type { TicketClaim } from "@nexul/client-core/ticketClaim";
import type { Lane, LanePR, LaneReason } from "@nexul/client-core/ticketLane";

import type { TicketRow } from "@/models/Ticket";

// The status hue of each lane's dot: waiting on the viewer, live, idle, good to go.
export const laneDot: Record<Lane, string> = {
  needs_you: "bg-warning-mark",
  working: "bg-info",
  in_review: "bg-muted-foreground",
  ready_to_merge: "bg-success",
};

export interface LaneItem {
  ticket: TicketRow & { claim?: TicketClaim | undefined };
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
