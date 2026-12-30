import { useRouter } from "expo-router";

import { StatusKind } from "@nexul/client-core/boardStage";

import { TicketFieldChip } from "@/components/board/TicketFieldChip";
import { Moved } from "@/components/Moved";
import { StatusGlyph } from "@/components/StatusGlyph";
import type { BoardStatus } from "@/models/Status";
import type { Ticket } from "@/models/Ticket";

export const TicketStatusChip = ({ ticket, status }: { ticket: Ticket; status: BoardStatus | undefined }) => {
  const router = useRouter();
  const kind = status?.kind ?? StatusKind.Backlog;
  return (
    <TicketFieldChip
      ticket={ticket}
      permission="tickets:write"
      verb="change a ticket's status"
      name="Change status"
      reads={`Status, ${status?.name ?? "none"}`}
      label={status?.name ?? "Status"}
      leading={
        <Moved on={kind}>
          <StatusGlyph kind={kind} />
        </Moved>
      }
      onPress={() =>
        router.push({
          pathname: "/board/status-picker",
          params: { ticketId: ticket.id, projectId: ticket.project_id, currentStatusId: ticket.status },
        })
      }
    />
  );
};
