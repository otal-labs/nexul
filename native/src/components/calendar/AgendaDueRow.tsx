import { useRouter } from "expo-router";
import { memo } from "react";

import { AgendaRow } from "@/components/calendar/AgendaRow";
import { ticketQuery } from "@/hooks/TicketHooks";
import { useReadAhead } from "@/lib/readAhead";
import { ticketKey, type Ticket } from "@/models/Ticket";

// A ticket due that day, which lasts all day, so it carries "Due" where a meeting carries its hours.
export const AgendaDueRow = memo(({ ticket, prefix }: { ticket: Ticket; prefix: string | undefined }) => {
  const router = useRouter();
  const readAhead = useReadAhead();
  const open = () => {
    readAhead(ticketQuery.options(ticket.id, ""));
    router.push(`/board/ticket/${ticket.id}`, { withAnchor: true });
  };
  return <AgendaRow time="Due" title={ticket.title} sub={prefix && ticketKey(ticket, prefix)} onPress={open} />;
});
AgendaDueRow.displayName = "AgendaDueRow";
