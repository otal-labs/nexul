import type { TicketClaim } from "@nexul/client-core/ticketClaim";
import type { LaneItem } from "@nexul/client-core/ticketLane";

import { runRoute } from "@/models/Play";

export interface LaneTicket {
  id: string;
  project_id: string;
  number: number;
  title: string;
  updated_at: string;
  claim?: TicketClaim | undefined;
}

// A question opens its run, where the phone answers it; every other row opens the ticket.
export const laneRowRoute = (item: LaneItem<LaneTicket>): string =>
  item.reason === "question" && item.trail_id ? runRoute("board", item.trail_id) : `/board/ticket/${item.ticket.id}`;
