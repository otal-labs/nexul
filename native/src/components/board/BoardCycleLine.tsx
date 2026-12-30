import { View } from "react-native";

import { cycleTiming } from "@nexul/client-core/cycles";
import { isDone } from "@nexul/client-core/openTickets";

import { Text } from "@/components/ui/text";
import type { Category } from "@/hooks/CategoryHooks";
import { formatShortDay } from "@/lib/time";
import type { BoardStatus } from "@/models/Status";
import type { Ticket } from "@/models/Ticket";

interface BoardCycleLineProps {
  cycle: Category;
  statuses: BoardStatus[];
  tickets: Ticket[];
  // False while the done tickets are on their way, so there is no share of them to tell yet.
  doneIn: boolean;
}

// The cycle the board is looked at by: its name, where it stands today, how many of its tickets are done, and its days.
export const BoardCycleLine = ({ cycle, statuses, tickets, doneIn }: BoardCycleLineProps) => {
  const inCycle = tickets.filter((t) => t.category_id === cycle.id);
  const done = inCycle.filter((t) => isDone(t, statuses)).length;
  const range = `${formatShortDay(cycle.starts_on)} – ${formatShortDay(cycle.ends_on)}`;
  // An empty cycle has nothing to count, as on the web's lane.
  const progress = doneIn && inCycle.length > 0 && `${done} of ${inCycle.length} done`;
  const stands = [cycleTiming(cycle), progress].filter(Boolean).join(" · ");
  return (
    <View accessible aria-label={[`Cycle ${cycle.name}`, range, stands].join(", ")} className="px-5 pb-2 pt-1">
      <Text className="text-body font-medium">{cycle.name}</Text>
      <Text className="text-row tabular-nums text-muted-foreground">{`${stands} · ${range}`}</Text>
    </View>
  );
};
