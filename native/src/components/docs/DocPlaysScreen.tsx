import { View } from "react-native";

import { ActiveRunLine } from "@/components/plays/ActiveRunLine";
import { TargetPlaysSection } from "@/components/plays/TargetPlaysSection";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenScroll } from "@/components/screen/Screen";
import { Text } from "@/components/ui/text";
import { useFetchDoc } from "@/hooks/DocHooks";
import { useFetchApplicablePlays } from "@/hooks/PlayHooks";
import { useFetchTargetRuns } from "@/hooks/TrailHooks";

// What agents can do with a doc and what they did, apart from its text; opened from the doc's menu.
export const DocPlaysScreen = ({ docId, projectId }: { docId: string; projectId: string }) => {
  const { data: doc } = useFetchDoc(docId);
  const { data: plays } = useFetchApplicablePlays(projectId, "doc", undefined);
  const { data: runs } = useFetchTargetRuns("doc", docId);
  const nothing = plays?.every((play) => !play.can_run) && runs?.length === 0;
  return (
    <Screen title="Plays and runs">
      <ScreenScroll>
        <RecordTitle title="Plays and runs" eyebrow={doc?.title} />
        <View className="gap-3.5 px-4">
          <ActiveRunLine targetType="doc" targetId={docId} tab="more" />
          {nothing && <Text className="px-1 text-label text-muted-foreground">No play you can run fits this doc, and none has run on it.</Text>}
          <TargetPlaysSection targetType="doc" targetId={docId} projectId={projectId} tab="more" />
        </View>
      </ScreenScroll>
    </Screen>
  );
};
