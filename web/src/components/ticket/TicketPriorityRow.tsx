import { CheckIcon } from "lucide-react";
import { useState } from "react";

import { PriorityIcon } from "@/components/board/PriorityIcon";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { PropertyRowTrigger } from "@/components/ticket/PropertyRowTrigger";
import { menuItemClass } from "@/components/ticket/ticketFormPillStyles";
import { rowIconClass, rowLabelClass, rowValueClass } from "@/components/ticket/ticketPropertyRowStyle";
import { useSetTicketPriority } from "@/hooks/TicketHooks";
import { cn } from "@/lib/utils";
import type { Ticket } from "@/models/Ticket";
import { PRIORITIES, priorityKey, priorityLabel, ticketPriority, type TicketPriority } from "@nexul/client-core/ticketPriority";

interface TicketPriorityRowProps {
  ticket: Ticket;
}

export const TicketPriorityRow = ({ ticket }: TicketPriorityRowProps) => {
  const [open, setOpen] = useState(false);
  const setPriority = useSetTicketPriority();
  const current = ticketPriority(ticket);
  const label = priorityLabel(current);

  const pick = (priority: TicketPriority) => {
    setOpen(false);
    if (priority !== current) setPriority.mutate({ id: ticket.id, priority });
  };

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <PropertyRowTrigger projectId={ticket.project_id} verb="set a ticket's priority" label={`Priority: ${label}`}>
          <span className={rowIconClass}>
            <PriorityIcon priority={current} />
          </span>
          <span className={rowLabelClass}>Priority</span>
          <span className={cn(rowValueClass, current === "" && "text-muted-foreground")}>{label}</span>
        </PropertyRowTrigger>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-44 p-1">
        <div className="flex flex-col gap-0.5">
          {PRIORITIES.map((priority) => (
            <button
              key={priorityKey(priority)}
              type="button"
              className={cn(menuItemClass, priority === "" && "text-muted-foreground")}
              onClick={() => pick(priority)}
            >
              <PriorityIcon priority={priority} />
              <span className="min-w-0 flex-1 truncate">{priorityLabel(priority)}</span>
              {priority === current && <CheckIcon className="size-3.5 shrink-0 text-muted-foreground" aria-hidden />}
            </button>
          ))}
        </div>
      </PopoverContent>
    </Popover>
  );
};
