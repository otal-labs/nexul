import { useRouter } from "expo-router";
import { View } from "react-native";

import { TicketFieldButton } from "@/components/board/TicketFieldButton";
import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";
import { statusStageDot, type BoardStatus } from "@/models/Status";
import type { Ticket } from "@/models/Ticket";

interface TicketStatusFieldProps {
  ticket: Ticket;
  status: BoardStatus | undefined;
}

export const TicketStatusField = ({ ticket, status }: TicketStatusFieldProps) => {
  const router = useRouter();
  return (
    <TicketFieldButton
      ticket={ticket}
      permission="tickets:write"
      verb="change a ticket's status"
      name="Change status"
      reads={`Status, ${status?.name ?? "none"}`}
      onPress={() =>
        router.push({
          pathname: "/board/status-picker",
          params: { ticketId: ticket.id, projectId: ticket.project_id, currentStatusId: ticket.status },
        })
      }
    >
      {status && <View className={cn("size-2 rounded-full", statusStageDot(status.kind))} />}
      <Text className="text-sm">{status?.name ?? "Status"}</Text>
    </TicketFieldButton>
  );
};
