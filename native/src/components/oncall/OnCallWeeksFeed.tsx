import { LegendList } from "@legendapp/list/react-native";
import { useCallback, type ReactElement } from "react";

import type { OnCallWeek } from "@nexul/client-core/onCall";

import { OnCallWeekRow } from "@/components/oncall/OnCallWeekRow";
import { RefreshList } from "@/components/RefreshList";
import { useScreenList } from "@/components/screen/Screen";

interface OnCallWeeksFeedProps {
  projectId: string;
  weeks: OnCallWeek[];
  me: string;
  people: string[] | undefined;
  header: ReactElement;
  refreshing: boolean;
  onRefresh: () => void;
}

export const OnCallWeeksFeed = ({ projectId, weeks, me, people, header, refreshing, onRefresh }: OnCallWeeksFeedProps) => {
  const { progressViewOffset, ...list } = useScreenList();
  const renderWeek = useCallback(({ item }: { item: OnCallWeek }) => <OnCallWeekRow projectId={projectId} week={item} me={me} people={people} />, [projectId, me, people]);
  return (
    <LegendList
      {...list}
      className="flex-1"
      data={weeks}
      keyExtractor={(week) => week.starts_at}
      renderItem={renderWeek}
      estimatedItemSize={58}
      // Whom to ask is being picked inside a row.
      recycleItems={false}
      ListHeaderComponent={header}
      refreshControl={<RefreshList refreshing={refreshing} onRefresh={onRefresh} progressViewOffset={progressViewOffset} />}
    />
  );
};
