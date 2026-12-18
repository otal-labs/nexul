import ChevronDown from "lucide-react-native/icons/chevron-down";
import ChevronUp from "lucide-react-native/icons/chevron-up";
import ChevronsUp from "lucide-react-native/icons/chevrons-up";
import Equal from "lucide-react-native/icons/equal";
import Minus from "lucide-react-native/icons/minus";
import type { LucideIcon } from "lucide-react-native";

import { priorityLabel, TicketPriority } from "@nexul/client-core/ticketPriority";

import { Icon } from "@/components/ui/icon";
import { cn } from "@/lib/utils";

// The web's marks: urgent and high take the hues the board uses for trouble and attention, the rest stay muted.
const MARKS: Record<TicketPriority, { icon: LucideIcon; color: string }> = {
  urgent: { icon: ChevronsUp, color: "text-destructive" },
  high: { icon: ChevronUp, color: "text-warning" },
  normal: { icon: Equal, color: "text-muted-foreground" },
  low: { icon: ChevronDown, color: "text-muted-foreground" },
  "": { icon: Minus, color: "text-muted-foreground" },
};

export const PriorityIcon = ({ priority, className }: { priority: TicketPriority; className?: string }) => (
  <Icon as={MARKS[priority].icon} className={cn("size-4", MARKS[priority].color, className)} />
);

// Only urgent and high earn a mark on a board row, so a row with no priority looks as it always did.
export const isMarkedPriority = (priority: TicketPriority) => priority === TicketPriority.Urgent || priority === TicketPriority.High;

export const PriorityMark = ({ priority }: { priority: TicketPriority }) => {
  if (!isMarkedPriority(priority)) return null;
  return (
    <Icon
      as={MARKS[priority].icon}
      className={cn("size-3.5", MARKS[priority].color)}
      strokeWidth={2.5}
      role="img"
      aria-label={`${priorityLabel(priority)} priority`}
    />
  );
};
