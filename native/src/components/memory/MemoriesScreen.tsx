import { Stack, useRouter } from "expo-router";
import ChevronRight from "lucide-react-native/icons/chevron-right";
import { Pressable, ScrollView, View } from "react-native";

import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ScreenHeader } from "@/components/ScreenHeader";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useFetchMemories } from "@/hooks/MemoryHooks";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useSelectedWorkspace } from "@/hooks/WorkspaceHooks";
import { cn } from "@/lib/utils";
import type { Memory } from "@/models/Memory";

interface MemoryRowProps {
  memory: Memory;
  projectKey: string | undefined;
  first: boolean;
  onOpen: () => void;
}

// The amber dot marks a memory whose saved text agents don't read yet, as on the web's list.
const MemoryRow = ({ memory, projectKey, first, onOpen }: MemoryRowProps) => (
  <Pressable
    role="button"
    accessibilityLabel={memory.unpublished_changes ? `${memory.title}, unpublished changes` : memory.title}
    onPress={onOpen}
    className={cn("min-h-14 flex-row items-center gap-3 px-4 py-3 active:bg-accent", !first && "border-t border-border")}
  >
    <View className="min-w-0 flex-1 gap-0.5">
      <Text numberOfLines={2} className="text-body font-medium">
        {memory.title}
      </Text>
      {memory.when_to_use !== "" && (
        <Text numberOfLines={2} className="text-row text-muted-foreground">
          {memory.when_to_use}
        </Text>
      )}
    </View>
    {memory.unpublished_changes && <View className="size-2 rounded-full bg-warning-mark" />}
    {projectKey && <Text className="font-mono text-xs text-muted-foreground">{projectKey}</Text>}
    <Icon as={ChevronRight} size={16} className="text-muted-foreground" />
  </Pressable>
);

// The workspace's memories the viewer may read, read-only: writing and publishing stay on the web.
export const MemoriesScreen = () => {
  const router = useRouter();
  const workspace = useSelectedWorkspace();
  const { data: memories, error, isPending } = useFetchMemories();
  const keys = new Map(useFetchProjects().data?.map((p) => [p.id, p.prefix]));

  return (
    <ScrollView className="flex-1 bg-background" contentContainerClassName="pb-8">
      <Stack.Screen options={{ title: "Memories" }} />
      <ScreenHeader eyebrow={workspace?.name} title="Memories" meta="What agents read before they work" className="pt-2" />
      <View className="gap-4 px-4">
        {isPending && <LoadingDisplay message="Loading memories" />}
        {error && <ErrorDisplay error={error} notFound="You can't read this workspace's memories." className="px-0" />}
        {memories && memories.length === 0 && <EmptyRow message="No memories yet. They are written on the web or by agents." />}
        {memories && memories.length > 0 && (
          <View className="overflow-hidden rounded-xl border border-border bg-card">
            {memories.map((memory, i) => (
              <MemoryRow key={memory.id} memory={memory} projectKey={keys.get(memory.project_id)} first={i === 0} onOpen={() => router.push(`/more/memories/${memory.id}`)} />
            ))}
          </View>
        )}
      </View>
    </ScrollView>
  );
};
