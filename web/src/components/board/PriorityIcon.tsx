import { ChevronDown, ChevronsUp, ChevronUp, Equal, Minus, type LucideIcon } from "lucide-react";

import { cn } from "@/lib/utils";
import { priorityLabel, TicketPriority } from "@nexul/client-core/ticketPriority";

// Urgent and high take the status hues the board already uses for trouble and attention; the rest stay ink-muted.
const MARKS: Record<TicketPriority, { icon: LucideIcon; color: string }> = {
  urgent: { icon: ChevronsUp, color: "text-destructive" },
  high: { icon: ChevronUp, color: "text-warning" },
  normal: { icon: Equal, color: "text-muted-foreground" },
  low: { icon: ChevronDown, color: "text-muted-foreground" },
  "": { icon: Minus, color: "text-muted-foreground" },
};

interface PriorityIconProps {
  priority: TicketPriority;
  className?: string;
}

export const PriorityIcon = ({ priority, className }: PriorityIconProps) => {
  const { icon: Icon, color } = MARKS[priority];
  return <Icon className={cn("size-3.5 shrink-0", color, className)} aria-hidden />;
};

// The card's mark: only urgent and high earn one, so a card with no priority set looks as it always did.
export const PriorityMark = ({ priority }: { priority: TicketPriority }) => {
  if (priority !== TicketPriority.Urgent && priority !== TicketPriority.High) return null;
  const { icon: Icon, color } = MARKS[priority];
  const label = `${priorityLabel(priority)} priority`;
  return (
    <Icon data-slot="priority-mark" className={cn("size-3.5 shrink-0", color)} strokeWidth={2.5} role="img" aria-label={label}>
      <title>{label}</title>
    </Icon>
  );
};
