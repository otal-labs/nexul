import { useState } from "react";

import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { hueStyle, ticketTypeColor } from "@/components/board/ticketTypeColor";
import { TicketTypeIcon } from "@/components/board/ticketTypeIcon";
import { PropertyRowTrigger } from "@/components/ticket/PropertyRowTrigger";
import { menuItemClass } from "@/components/ticket/ticketFormPillStyles";
import { rowIconClass, rowLabelClass, rowValueClass } from "@/components/ticket/ticketPropertyRowStyle";
import { TicketTypeOption } from "@/components/ticket/TicketTypeOption";
import { useSetTicketType } from "@/hooks/TicketHooks";
import { useFetchProjectTicketTypes } from "@/hooks/TicketTypeHooks";
import { cn } from "@/lib/utils";
import type { Ticket } from "@/models/Ticket";

interface TicketTypeRowProps {
  ticket: Ticket;
}

export const TicketTypeRow = ({ ticket }: TicketTypeRowProps) => {
  const [open, setOpen] = useState(false);
  const setType = useSetTicketType();
  const { data: ticketTypes } = useFetchProjectTicketTypes(ticket.project_id);
  const types = ticketTypes ?? [];
  const current = types.find((t) => t.id === ticket.type_id);

  const content = (
    <>
      <span className={rowIconClass} style={hueStyle(current?.color)}>
        <TicketTypeIcon typeName={current?.name ?? ""} className={cn("size-3.5", ticketTypeColor(current?.name ?? "", current?.color))} aria-hidden />
      </span>
      <span className={rowLabelClass}>Type</span>
      <span className={cn(rowValueClass, !current && "text-muted-foreground")}>{current?.name ?? "No type"}</span>
    </>
  );

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <PropertyRowTrigger projectId={ticket.project_id} verb="change a ticket's type" label={`Type: ${current?.name ?? "no type"}`}>
          {content}
        </PropertyRowTrigger>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-44 p-1">
        <div className="flex flex-col gap-0.5">
          {types.map((type) => (
            <button
              key={type.id}
              type="button"
              className={menuItemClass}
              style={hueStyle(type.color)}
              onClick={() => {
                setOpen(false);
                setType.mutate({ id: ticket.id, typeId: type.id });
              }}
            >
              <TicketTypeOption name={type.name} selected={type.id === current?.id} iconClassName={ticketTypeColor(type.name, type.color)} />
            </button>
          ))}
          {types.length === 0 && <p className="px-2.5 py-1.5 text-xs text-muted-foreground">No types</p>}
        </div>
      </PopoverContent>
    </Popover>
  );
};
