import { SquareKanban } from "lucide-react";
import { useState } from "react";

import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { StatusMark } from "@/components/board/StatusIcon";
import { StatusTransitionButtons } from "@/components/ticket/StatusTransitionButtons";
import { PropertyRowTrigger } from "@/components/ticket/PropertyRowTrigger";
import { rowIconClass, rowLabelClass, rowValueClass } from "@/components/ticket/ticketPropertyRowStyle";
import { useTicketStatus } from "@/hooks/StatusHooks";
import { useUpdateTicketStatus } from "@/hooks/TicketHooks";
import type { Ticket } from "@/models/Ticket";

interface TicketStatusRowProps {
  ticket: Ticket;
}

export const TicketStatusRow = ({ ticket }: TicketStatusRowProps) => {
  const [open, setOpen] = useState(false);
  const updateStatus = useUpdateTicketStatus();
  const { status, isPending } = useTicketStatus(ticket);
  const name = status?.name ?? (isPending ? "" : "Unknown status");
  const content = (
    <>
      <span className={rowIconClass}>
        <SquareKanban className="size-3.5" aria-hidden />
      </span>
      <span className={rowLabelClass}>Status</span>
      <span className="flex min-w-0 items-center gap-1.5">
        {status && <StatusMark status={status} className="size-3.5" />}
        <span className={rowValueClass}>{name}</span>
      </span>
    </>
  );

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <PropertyRowTrigger projectId={ticket.project_id} verb="change a ticket's status" label={`Status: ${name}`}>
          {content}
        </PropertyRowTrigger>
      </PopoverTrigger>
      <PopoverContent className="w-44 p-1" align="start">
        <StatusTransitionButtons
          ticket={ticket}
          onTransition={(statusId) => {
            setOpen(false);
            updateStatus.mutate({ id: ticket.id, status: statusId });
          }}
        />
      </PopoverContent>
    </Popover>
  );
};
