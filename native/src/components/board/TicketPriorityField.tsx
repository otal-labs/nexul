import { useRouter } from "expo-router";

import { priorityLabel, ticketPriority } from "@nexul/client-core/ticketPriority";

import { PriorityIcon } from "@/components/board/PriorityIcon";
import { TicketFieldButton } from "@/components/board/TicketFieldButton";
import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";
import type { Ticket } from "@/models/Ticket";

export const TicketPriorityField = ({ ticket }: { ticket: Ticket }) => {
  const router = useRouter();
  const priority = ticketPriority(ticket);
  return (
    <TicketFieldButton
      ticket={ticket}
      permission="tickets:write"
      verb="set a ticket's priority"
      name="Change priority"
      reads={`Priority, ${priorityLabel(priority)}`}
      onPress={() => router.push({ pathname: "/board/priority-picker", params: { ticketId: ticket.id } })}
    >
      <PriorityIcon priority={priority} />
      <Text className={cn("text-sm", priority === "" && "text-muted-foreground")}>{priorityLabel(priority)}</Text>
    </TicketFieldButton>
  );
};
