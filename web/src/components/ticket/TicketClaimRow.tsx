import { LockKeyhole } from "lucide-react";
import { useState } from "react";

import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { PropertyRowTrigger } from "@/components/ticket/PropertyRowTrigger";
import { menuItemClass } from "@/components/ticket/ticketFormPillStyles";
import { rowIconClass, rowLabelClass, rowValueClass } from "@/components/ticket/ticketPropertyRowStyle";
import { useReleaseTicketClaim } from "@/hooks/TicketHooks";
import { cn } from "@/lib/utils";
import { claimTitle, type Ticket } from "@/models/Ticket";
import { formatClockTime } from "@/utils/TimeUtility";

// Shown only while someone holds or held a claim; releasing is the way to free a ticket a stopped agent kept.
export const TicketClaimRow = ({ ticket }: { ticket: Ticket }) => {
  const [open, setOpen] = useState(false);
  const release = useReleaseTicketClaim();
  const claim = ticket.claim;
  if (!claim) return null;
  const value = claim.until ? `${claim.by} · until ${formatClockTime(claim.until)}` : `${claim.by} · lapsed`;

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <PropertyRowTrigger projectId={ticket.project_id} verb="release a ticket's claim" label={claimTitle(claim)}>
          <span className={rowIconClass}>
            <LockKeyhole className="size-3.5" aria-hidden />
          </span>
          <span className={rowLabelClass}>Claimed</span>
          <span className={cn(rowValueClass, !claim.until && "text-warning")}>{value}</span>
        </PropertyRowTrigger>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-44 p-1">
        <button
          type="button"
          className={menuItemClass}
          onClick={() => {
            setOpen(false);
            release.mutate({ id: ticket.id });
          }}
        >
          Release claim
        </button>
      </PopoverContent>
    </Popover>
  );
};
