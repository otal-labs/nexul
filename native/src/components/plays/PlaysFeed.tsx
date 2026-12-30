import { LegendList } from "@legendapp/list/react-native";
import type { ReactNode } from "react";
import { View } from "react-native";

import { NowRuns } from "@/components/now/NowRuns";
import { PlayRow } from "@/components/plays/PlayRow";
import { RefreshList } from "@/components/RefreshList";
import { useScreenList } from "@/components/screen/Screen";
import { SectionHead } from "@/components/SectionHead";
import { Text } from "@/components/ui/text";
import type { WorkspacePlay } from "@/models/Play";

const renderPlay = ({ item }: { item: WorkspacePlay }) => <PlayRow play={item} />;

interface PlaysFeedProps {
  plays: WorkspacePlay[];
  header: ReactNode;
  refreshing: boolean;
  onRefresh: () => void;
}

// What runs now, then a row per play.
export const PlaysFeed = ({ plays, header, refreshing, onRefresh }: PlaysFeedProps) => {
  const { progressViewOffset, ...list } = useScreenList();
  return (
    <LegendList
      {...list}
      className="flex-1"
      data={plays}
      keyExtractor={(play) => play.id}
      renderItem={renderPlay}
      estimatedItemSize={48}
      keyboardShouldPersistTaps="handled"
      ListHeaderComponent={
        <>
          {header}
          <View className="gap-3.5 px-4 pb-2">
            <NowRuns plays={plays} empty={<Text className="px-1 text-label text-muted-foreground">Nothing running</Text>} />
          </View>
          <SectionHead trailing={String(plays.length)}>Plays</SectionHead>
        </>
      }
      ListFooterComponent={<Text className="px-5 pt-4 text-row text-muted-foreground">New plays and their auto plays are set up on the web.</Text>}
      refreshControl={<RefreshList refreshing={refreshing} onRefresh={onRefresh} progressViewOffset={progressViewOffset} />}
    />
  );
};
