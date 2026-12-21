import type { TicketClaim } from "@nexul/client-core/ticketClaim";

import type { TicketRow } from "@/models/Ticket";

export type LaneTicket = TicketRow & { claim?: TicketClaim | undefined };
