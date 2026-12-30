import { priorityLabel, TicketPriority } from "@nexul/client-core/ticketPriority";

import { ChevronDown, ChevronsUp, ChevronUp, Equal, type Glyph, Minus } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { cn } from "@/lib/utils";

// The web's marks: urgent and high take the hues the board uses for trouble and attention, the rest stay muted.
const MARKS: Record<TicketPriority, { icon: Glyph; color: string }> = {
  urgent: { icon: ChevronsUp, color: "text-destructive" },
  high: { icon: ChevronUp, color: "text-warning" },
  normal: { icon: Equal, color: "text-muted-foreground" },
  low: { icon: ChevronDown, color: "text-muted-foreground" },
  "": { icon: Minus, color: "text-muted-foreground" },
};

export const PriorityIcon = ({ priority }: { priority: TicketPriority }) => (
  <Icon as={MARKS[priority].icon} className={cn("size-4", MARKS[priority].color)} />
);

// Only urgent and high earn a mark on a board row, so a row with no priority looks as it always did.
export const isMarkedPriority = (priority: TicketPriority) => priority === TicketPriority.Urgent || priority === TicketPriority.High;

export const PriorityMark = ({ priority }: { priority: TicketPriority }) => {
  if (!isMarkedPriority(priority)) return null;
  return (
    <Icon
      as={MARKS[priority].icon}
      className={cn("size-3.5", MARKS[priority].color)}
      aria-label={`${priorityLabel(priority)} priority`}
    />
  );
};
