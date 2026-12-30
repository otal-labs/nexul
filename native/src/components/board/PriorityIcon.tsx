import { priorityLabel, TicketPriority } from "@nexul/client-core/ticketPriority";

import { PriorityHigh, PriorityLow, PriorityMedium, PriorityNone, PriorityUrgent, type Glyph } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { cn } from "@/lib/utils";

// Bars that rise with the level, so one ink tells them apart; only urgent is trouble enough to take a hue.
const MARKS: Record<TicketPriority, { icon: Glyph; color: string }> = {
  urgent: { icon: PriorityUrgent, color: "text-destructive" },
  high: { icon: PriorityHigh, color: "text-muted-foreground" },
  normal: { icon: PriorityMedium, color: "text-muted-foreground" },
  low: { icon: PriorityLow, color: "text-muted-foreground" },
  "": { icon: PriorityNone, color: "text-muted-foreground" },
};

export const PriorityIcon = ({ priority, className }: { priority: TicketPriority; className?: string }) => (
  <Icon as={MARKS[priority].icon} className={cn("size-[18px]", MARKS[priority].color, className)} />
);

// Only urgent and high earn a mark on a board row, so a row with no priority carries nothing for it.
export const isMarkedPriority = (priority: TicketPriority) => priority === TicketPriority.Urgent || priority === TicketPriority.High;

export const PriorityMark = ({ priority }: { priority: TicketPriority }) => {
  if (!isMarkedPriority(priority)) return null;
  return <Icon as={MARKS[priority].icon} className={cn("size-[18px]", MARKS[priority].color)} aria-label={`${priorityLabel(priority)} priority`} />;
};
