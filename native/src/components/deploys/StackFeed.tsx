import { LegendList } from "@legendapp/list/react-native";
import { useCallback, useMemo, useState } from "react";

import type { CatalogHealth } from "@nexul/client-core/catalog";

import { stackStanding, type StackStanding, type Standing } from "@/components/deploys/stackStanding";
import { AttentionRow, StackRow } from "@/components/deploys/StackRow";
import { EmptyState } from "@/components/EmptyState";
import { useScreenList } from "@/components/screen/Screen";
import { SectionHead } from "@/components/SectionHead";
import { Segments, type Segment } from "@/components/Segments";
import { CircleCheck } from "@/components/ui/glyphs";
import type { StackWithLatestDeploy } from "@/hooks/StackHooks";

type View = "all" | "failing" | "deploying";

type Item =
  | { kind: "head"; key: string; title: string; count: number }
  | { kind: "attention"; key: string; row: StackStanding; first: boolean; last: boolean }
  | { kind: "stack"; key: string; row: StackStanding };

const NEEDS_A_LOOK: Record<View, Standing[]> = { all: ["failing", "deploying", "unread"], failing: ["failing"], deploying: ["deploying"] };

// What needs a look first, then what is well, then what was never deployed.
const itemsOf = (rows: StackStanding[], view: View): Item[] => {
  const look = NEEDS_A_LOOK[view].flatMap((standing) => rows.filter((r) => r.standing === standing));
  const attention = look.map((row, i): Item => ({ kind: "attention", key: row.stack.id, row, first: i === 0, last: i === look.length - 1 }));
  if (view !== "all") return attention;
  const group = (title: string, standing: Standing): Item[] => {
    const found = rows.filter((r) => r.standing === standing);
    if (found.length === 0) return [];
    return [{ kind: "head", key: title, title, count: found.length }, ...found.map((row): Item => ({ kind: "stack", key: row.stack.id, row }))];
  };
  return [...attention, ...group("Healthy", "healthy"), ...group("No deploys", "undeployed")];
};

interface StackFeedProps {
  rows: StackWithLatestDeploy[];
  health: ReadonlyMap<string, CatalogHealth> | undefined;
  onSelect: (id: string) => void;
}

export const StackFeed = ({ rows, health, onSelect }: StackFeedProps) => {
  const { progressViewOffset: _pull, ...list } = useScreenList();
  const [picked, setPicked] = useState<View>("all");
  const standings = useMemo(() => rows.map((row) => stackStanding(row, health?.get(row.stack.id))), [rows, health]);
  const failing = standings.filter((r) => r.standing === "failing").length;
  const deploying = standings.filter((r) => r.standing === "deploying").length;
  const split = failing + deploying > 0;
  // The last one settled takes the choice with it, and the list is whole again.
  const view = split ? picked : "all";
  const items = useMemo(() => itemsOf(standings, view), [standings, view]);
  const segments: Segment<View>[] = [
    { value: "all", label: "All", count: rows.length },
    { value: "failing", label: "Failing", count: failing },
    { value: "deploying", label: "Deploying", count: deploying },
  ];

  const renderItem = useCallback(
    ({ item }: { item: Item }) => (
      <>
        {item.kind === "head" && <SectionHead trailing={String(item.count)}>{item.title}</SectionHead>}
        {item.kind === "attention" && (
          <AttentionRow
            stack={item.row.stack}
            latest={item.row.latest}
            dot={item.row.dot}
            reason={item.row.reason}
            since={item.row.since}
            first={item.first}
            last={item.last}
            onOpen={onSelect}
          />
        )}
        {item.kind === "stack" && <StackRow stack={item.row.stack} latest={item.row.latest} dot={item.row.dot} onOpen={onSelect} />}
      </>
    ),
    [onSelect],
  );

  return (
    <LegendList
      {...list}
      className="flex-1"
      data={items}
      keyExtractor={(item) => item.key}
      getItemType={(item) => item.kind}
      estimatedItemSize={50}
      ListHeaderComponent={split ? <Segments label="Show" value={view} onChange={setPicked} segments={segments} className="mb-2" /> : null}
      ListEmptyComponent={<EmptyState size="compact" icon={CircleCheck} title={view === "failing" ? "Nothing is failing" : "Nothing is deploying"} />}
      renderItem={renderItem}
    />
  );
};
