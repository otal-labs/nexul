import { useLocalSearchParams } from "expo-router";
import { View } from "react-native";

import { DocBody } from "@/components/docs/DocBody";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { MemoryPublishState } from "@/components/memory/MemoryPublishState";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenScroll } from "@/components/screen/Screen";
import { RecordSkeleton } from "@/components/Skeleton";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { useFetchMemory } from "@/hooks/MemoryHooks";
import { useFetchProject } from "@/hooks/ProjectHooks";

// One memory as people read it, with which copy agents read; publishing needs the web app's own sign-in, so it isn't here.
export const MemoryScreen = () => {
  const { id } = useLocalSearchParams<{ id: string }>();
  const { data: memory, error, isPending } = useFetchMemory(id);
  const project = useFetchProject(memory?.project_id).data;
  const waiting = memory && (memory.state === "draft" || memory.unpublished_changes);

  return (
    <Screen title={memory?.title ?? "Memory"}>
      <ScreenScroll>
        {isPending && <RecordSkeleton message="Loading the memory" />}
        {error && <ErrorDisplay error={error} notFound="This memory doesn't exist or you can't read it." />}
        {memory && (
          <>
            <RecordTitle
              eyebrow={project?.name}
              title={memory.title}
              meta={
                <View className="gap-0.5 pt-1">
                  <MemoryPublishState memory={memory} />
                  {waiting && <Text className="text-label text-muted-foreground">Publish it from the web app.</Text>}
                </View>
              }
            />
            {memory.when_to_use !== "" && (
              <Well title="When to use" className="mx-4 mb-4">
                <Text selectable className="px-4 pb-3 text-body text-soft-foreground">
                  {memory.when_to_use}
                </Text>
              </Well>
            )}
            <View className="px-5">
              <DocBody body={memory.body} />
            </View>
          </>
        )}
      </ScreenScroll>
    </Screen>
  );
};
