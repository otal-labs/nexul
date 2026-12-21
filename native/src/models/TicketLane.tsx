import type { TicketClaim } from "@nexul/client-core/ticketClaim";
import type { Lane, LanePR, LaneReason } from "@nexul/client-core/ticketLane";

import { runRoute } from "@/models/Play";

export interface LaneTicket {
  id: string;
  project_id: string;
  number: number;
  title: string;
  updated_at: string;
  claim?: TicketClaim | undefined;
}

export interface LaneItem {
  ticket: LaneTicket;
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

// The status hue of each lane's dot, as on the web: waiting on the viewer, live, idle, good to go.
export const laneDot: Record<Lane, string> = {
  needs_you: "bg-warning-mark",
  working: "bg-info",
  in_review: "bg-muted-foreground",
  ready_to_merge: "bg-success",
};

// A question opens its run, where the phone answers it; every other row opens the ticket.
export const laneRowRoute = (item: LaneItem): string =>
  item.reason === "question" && item.trail_id ? runRoute("board", item.trail_id) : `/board/ticket/${item.ticket.id}`;
