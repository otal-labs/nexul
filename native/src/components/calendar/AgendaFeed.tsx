import { LegendList } from "@legendapp/list/react-native";
import { useCallback, useMemo, type ReactElement } from "react";
import { View } from "react-native";

import { AgendaDueRow } from "@/components/calendar/AgendaDueRow";
import { AgendaMeetingRow } from "@/components/calendar/AgendaMeetingRow";
import { RefreshList } from "@/components/RefreshList";
import { useScreenList } from "@/components/screen/Screen";
import { Text } from "@/components/ui/text";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { dateOf, type AgendaDay, type AgendaItem } from "@/lib/agenda";
import { formatDate } from "@/lib/time";
import { cn } from "@/lib/utils";
import type { Project } from "@/models/Project";

type AgendaListRow =
  | { kind: "day"; key: string; label: string; date: string | undefined }
  | { kind: "free"; key: string }
  | { kind: "item"; key: string; item: AgendaItem };

const itemKey = (item: AgendaItem) => (item.kind === "due" ? `due:${item.ticket.id}` : `${item.occurrence.meeting_id}:${item.occurrence.slot}`);

// Today always stands in the list, so an empty one reads as free and not as missing.
const agendaRows = (days: AgendaDay[], today: string): AgendaListRow[] => {
  const all = days.some((day) => day.key === today) ? days : [{ key: today, label: "Today", items: [] }, ...days].sort((a, b) => a.key.localeCompare(b.key));
  return all.flatMap((day): AgendaListRow[] => [
    { kind: "day", key: day.key, label: day.label, date: day.key === today ? formatDate(dateOf(today).toISOString()) : undefined },
    ...(day.items.length === 0 ? [{ kind: "free", key: `free:${day.key}` } as const] : []),
    ...day.items.map((item) => ({ kind: "item", key: `${day.key}:${itemKey(item)}`, item }) as const),
  ]);
};

const prefixOf = (projects: Project[] | undefined, id: string) => projects?.find((project) => project.id === id)?.prefix;

// Today in ink with its date beside it; the days after it step back.
const DayHead = ({ label, date }: { label: string; date: string | undefined }) => (
  <View className="min-h-12 flex-row items-end gap-2 px-5 pb-1.5">
    <Text role="heading" className={cn("text-label font-medium", date ? "font-semibold" : "text-muted-foreground")}>
      {label}
    </Text>
    {date && <Text className="text-label text-muted-foreground">{date}</Text>}
  </View>
);

interface AgendaFeedProps {
  days: AgendaDay[];
  // The day it is, as YYYY-MM-DD.
  today: string;
  header: ReactElement;
  refreshing: boolean;
  onRefresh: () => void;
}

export const AgendaFeed = ({ days, today, header, refreshing, onRefresh }: AgendaFeedProps) => {
  const { progressViewOffset, ...list } = useScreenList();
  const { data: projects } = useFetchProjects();
  const rows = useMemo(() => agendaRows(days, today), [days, today]);
  const renderRow = useCallback(
    ({ item: row }: { item: AgendaListRow }) => (
      <>
        {row.kind === "day" && <DayHead label={row.label} date={row.date} />}
        {row.kind === "free" && <Text className="px-5 py-2 text-label text-muted-foreground">Nothing today</Text>}
        {row.kind === "item" && row.item.kind === "due" && <AgendaDueRow ticket={row.item.ticket} prefix={prefixOf(projects, row.item.ticket.project_id)} />}
        {row.kind === "item" && row.item.kind === "meeting" && <AgendaMeetingRow meeting={row.item.meeting} occurrence={row.item.occurrence} />}
      </>
    ),
    [projects],
  );
  return (
    <LegendList
      {...list}
      className="flex-1"
      data={rows}
      keyExtractor={(row) => row.key}
      getItemType={(row) => row.kind}
      renderItem={renderRow}
      estimatedItemSize={52}
      ListHeaderComponent={header}
      refreshControl={<RefreshList refreshing={refreshing} onRefresh={onRefresh} progressViewOffset={progressViewOffset} />}
    />
  );
};
