import { View } from "react-native";

import { cycleTiming } from "@nexul/client-core/cycles";
import { StatusKind } from "@nexul/client-core/boardStage";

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
  doneIn?: boolean;
}

// The cycle the board is in: its days, where it stands today and how many of its tickets are done, by stage.
export const BoardCycleLine = ({ cycle, statuses, tickets, doneIn = true }: BoardCycleLineProps) => {
  const done = new Set(statuses.filter((s) => s.kind === StatusKind.Done).map((s) => s.id));
  const inCycle = tickets.filter((t) => t.category_id === cycle.id);
  const doneCount = inCycle.filter((t) => done.has(t.status)).length;
  const range = `${formatShortDay(cycle.starts_on)} – ${formatShortDay(cycle.ends_on)}`;
  const timing = cycleTiming(cycle);
  // An empty cycle has nothing to count, as on the web's lane.
  const progress = doneIn && inCycle.length > 0 ? `${doneCount}/${inCycle.length} done` : "";
  return (
    <View accessible aria-label={[`Cycle ${cycle.name}`, range, timing, progress].filter(Boolean).join(", ")} className="gap-0.5 px-5 pb-2">
      <View className="flex-row flex-wrap items-baseline gap-x-2">
        <Text className="text-row font-medium">{cycle.name}</Text>
        <Text className="font-mono text-xs text-muted-foreground">{range}</Text>
      </View>
      <Text className="text-xs text-muted-foreground">
        {timing}
        {progress ? <Text className="font-mono text-xs tabular-nums text-muted-foreground">{` · ${progress}`}</Text> : null}
      </Text>
    </View>
  );
};
