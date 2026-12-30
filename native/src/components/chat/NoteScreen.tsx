import { useLocalSearchParams } from "expo-router";
import { View } from "react-native";

import { MessageBody } from "@/components/chat/MessageBody";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenScroll } from "@/components/screen/Screen";
import { RecordSkeleton } from "@/components/Skeleton";
import { useFetchNoteMarkdown } from "@/hooks/AttachmentHooks";

// An Agent's note, read-only: editing stays on the web.
export const NoteScreen = () => {
  const { id, name = "Note" } = useLocalSearchParams<{ id: string; name?: string }>();
  const { data: markdown, error, isPending } = useFetchNoteMarkdown(id);
  return (
    <Screen title={name}>
      <ScreenScroll>
        {!isPending && <RecordTitle title={name} />}
        {isPending && <RecordSkeleton message="Loading the note" />}
        {error && <ErrorDisplay error={error} notFound="This note doesn't exist or was deleted." />}
        {markdown !== undefined && (
          <View className="gap-3 px-5">
            <MessageBody body={markdown} prose="reader" />
          </View>
        )}
      </ScreenScroll>
    </Screen>
  );
};
