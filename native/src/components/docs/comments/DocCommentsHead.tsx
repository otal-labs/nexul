import { useRouter } from "expo-router";
import { View } from "react-native";

import { ActionButton } from "@/components/action/ActionButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Skeleton } from "@/components/Skeleton";
import { MessageSquare } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import type { Doc } from "@/models/Doc";

interface DocCommentsHeadProps {
  doc: Doc;
  // Nothing open to show under it.
  empty: boolean;
  isPending: boolean;
  error: Error | null;
}

// Over the doc's comment threads: the way to a new one, or why there are none to read.
export const DocCommentsHead = ({ doc, empty, isPending, error }: DocCommentsHeadProps) => {
  const router = useRouter();
  return (
    <View className="gap-3 px-5 pb-3.5">
      {isPending && <Skeleton message="Loading the comments" rows={3} mark={0} sub className="px-0" />}
      {error && <ErrorDisplay error={error} className="px-0" />}
      {empty && !isPending && !error && <Text className="text-label text-muted-foreground">No open comments. Press Comment, then select the text you mean.</Text>}
      <ActionButton
        permission="docs:thread"
        projectId={doc.project_id}
        verb="comment on docs"
        name="Comment"
        variant="outline"
        size="sm"
        className="self-start"
        onPress={() => router.push({ pathname: "/more/docs/comment", params: { docId: doc.id } })}
      >
        <Icon as={MessageSquare} className="size-4" />
        <Text>Comment</Text>
      </ActionButton>
    </View>
  );
};
