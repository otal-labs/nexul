import { LegendList } from "@legendapp/list/react-native";
import type { ReactNode } from "react";
import { View } from "react-native";

import { NowRuns } from "@/components/now/NowRuns";
import { PlayRow } from "@/components/plays/PlayRow";
import { RefreshList } from "@/components/RefreshList";
import { useScreenList } from "@/components/screen/Screen";
import { SectionHead } from "@/components/SectionHead";
import { Text } from "@/components/ui/text";
import { useFetchWorkspaceQueued } from "@/hooks/PlayQueueHooks";
import { useNowRuns } from "@/hooks/TrailHooks";
import type { WorkspacePlay } from "@/models/Play";

const renderPlay = ({ item }: { item: WorkspacePlay }) => <PlayRow play={item} />;

interface PlaysFeedProps {
  plays: WorkspacePlay[];
  header: ReactNode;
  refreshing: boolean;
  onRefresh: () => void;
}

// What runs now, when anything does, then a row per play.
export const PlaysFeed = ({ plays, header, refreshing, onRefresh }: PlaysFeedProps) => {
  const list = useScreenList();
  const { runs } = useNowRuns(plays);
  const busy = runs.length + useFetchWorkspaceQueued(plays).length > 0;
  return (
    <LegendList
      {...list}
      className="flex-1"
      data={plays}
      keyExtractor={(play) => play.id}
      renderItem={renderPlay}
      estimatedItemSize={54}
      keyboardShouldPersistTaps="handled"
      ListHeaderComponent={
        <>
          {header}
          {busy && (
            <View className="gap-3.5 px-5 pb-2 pt-3">
              <NowRuns plays={plays} />
            </View>
          )}
          {/* The discs would stand against the way back right over them. */}
          {!busy && <View className="h-2.5" />}
          {busy && <SectionHead trailing={String(plays.length)}>Plays</SectionHead>}
        </>
      }
      ListFooterComponent={<Text className="px-5 pt-4 text-row text-muted-foreground">New plays and their auto plays are set up on the web.</Text>}
      refreshControl={<RefreshList refreshing={refreshing} onRefresh={onRefresh} />}
    />
  );
};
