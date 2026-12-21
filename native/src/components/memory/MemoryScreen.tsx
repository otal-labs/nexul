import { Stack, useLocalSearchParams } from "expo-router";
import { ScrollView, View } from "react-native";

import { DocBody } from "@/components/docs/DocBody";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { MemoryPublishState } from "@/components/memory/MemoryPublishState";
import { ScreenHeader } from "@/components/ScreenHeader";
import { SettingsCard } from "@/components/SettingsCard";
import { Text } from "@/components/ui/text";
import { useFetchMemory } from "@/hooks/MemoryHooks";
import { useFetchProject } from "@/hooks/ProjectHooks";

// One memory as people read it, with which copy agents read; publishing needs the web app's own sign-in, so it isn't here.
export const MemoryScreen = () => {
  const { id } = useLocalSearchParams<{ id: string }>();
  const { data: memory, error, isPending } = useFetchMemory(id);
  const project = useFetchProject(memory?.project_id).data;
  const waiting = memory && (memory.state === "draft" || memory.unpublished_changes);

  return (
    <ScrollView className="flex-1 bg-background" contentContainerClassName="pb-8">
      <Stack.Screen options={{ title: "Memory" }} />
      {isPending && <LoadingDisplay message="Loading the memory" />}
      {error && <ErrorDisplay error={error} notFound="This memory doesn't exist or you can't read it." />}
      {memory && (
        <>
          <ScreenHeader eyebrow={project?.name} title={memory.title} className="pt-2" />
          <View className="gap-6 px-4">
            <View className="gap-1">
              <MemoryPublishState memory={memory} />
              {waiting && <Text className="text-row text-muted-foreground">Publish it from the web app.</Text>}
            </View>
            {memory.when_to_use !== "" && (
              <SettingsCard title="When to use">
                <Text selectable className="px-4 py-3 text-body">
                  {memory.when_to_use}
                </Text>
              </SettingsCard>
            )}
            <DocBody body={memory.body} />
          </View>
        </>
      )}
    </ScrollView>
  );
};
