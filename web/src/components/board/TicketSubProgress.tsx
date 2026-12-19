import { ListTree } from "lucide-react";

import { subProgressLabel, type SubProgress } from "@nexul/client-core/ticketLinks";

import { cn } from "@/lib/utils";

interface TicketSubProgressProps {
  progress: SubProgress;
}

// A parent card's count of done sub-tickets; a signal like the blocked line, never a gate on moving the parent.
export const TicketSubProgress = ({ progress }: TicketSubProgressProps) => {
  const label = subProgressLabel(progress);
  return (
    <span data-slot="sub-progress" title={label} className="inline-flex shrink-0 items-center gap-1 font-mono tabular-nums">
      <ListTree className={cn("size-3.5", progress.done === progress.total && "text-success")} aria-hidden />
      <span aria-hidden>{`${progress.done}/${progress.total}`}</span>
      <span className="sr-only">{label}</span>
    </span>
  );
};
