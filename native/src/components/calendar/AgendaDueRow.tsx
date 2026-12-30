import { memo } from "react";

import { AgendaRow } from "@/components/calendar/AgendaRow";
import { useOpenTicket } from "@/hooks/useOpenTicket";
import { ticketKey, type Ticket } from "@/models/Ticket";

// A ticket due that day, which lasts all day, so it carries "Due" where a meeting carries its hours.
export const AgendaDueRow = memo(({ ticket, prefix }: { ticket: Ticket; prefix: string | undefined }) => {
  const openTicket = useOpenTicket();
  return <AgendaRow time="Due" title={ticket.title} sub={prefix && ticketKey(ticket, prefix)} onPress={() => openTicket(ticket.id)} />;
});
AgendaDueRow.displayName = "AgendaDueRow";
