import { LegendList } from "@legendapp/list/react-native";
import { useRouter } from "expo-router";
import { memo, useCallback, useMemo } from "react";
import { View } from "react-native";

import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Row } from "@/components/Row";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenFill, useScreenList } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { Brain } from "@/components/ui/glyphs";
import { Text } from "@/components/ui/text";
import { useFetchMemories } from "@/hooks/MemoryHooks";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useSelectedWorkspace } from "@/hooks/WorkspaceHooks";
import type { Memory } from "@/models/Memory";

interface MemoryRowProps {
  memory: Memory;
  projectKey: string | undefined;
  onOpen: (id: string) => void;
}

// The amber dot marks a memory whose saved text agents don't read yet, as on the web's list.
const MemoryRow = memo(({ memory, projectKey, onOpen }: MemoryRowProps) => (
  <Row
    lines={2}
    aria-label={memory.unpublished_changes ? `${memory.title}, unpublished changes` : memory.title}
    title={memory.title}
    sub={
      memory.when_to_use !== "" && (
        <Text numberOfLines={2} className="text-row text-muted-foreground">
          {memory.when_to_use}
        </Text>
      )
    }
    trailing={
      <View className="flex-row items-center gap-2">
        {memory.unpublished_changes && <View className="size-2 rounded-full bg-warning-mark" />}
        {!!projectKey && <Text className="text-row text-muted-foreground">{projectKey}</Text>}
      </View>
    }
    onPress={() => onOpen(memory.id)}
  />
));
MemoryRow.displayName = "MemoryRow";

const MemoriesFeed = ({ memories, error }: { memories: Memory[]; error: Error | null }) => {
  const router = useRouter();
  const { progressViewOffset: _, ...list } = useScreenList();
  const workspace = useSelectedWorkspace();
  const { data: projects } = useFetchProjects();
  const keys = useMemo(() => new Map(projects?.map((p) => [p.id, p.prefix])), [projects]);
  const open = useCallback((id: string) => router.push(`/more/memories/${id}`), [router]);
  const renderItem = useCallback(({ item }: { item: Memory }) => <MemoryRow memory={item} projectKey={keys.get(item.project_id)} onOpen={open} />, [keys, open]);
  return (
    <LegendList
      {...list}
      className="flex-1"
      data={memories}
      keyExtractor={(memory) => memory.id}
      estimatedItemSize={64}
      ListHeaderComponent={
        <>
          <RecordTitle eyebrow={workspace?.name} title="Memories" meta="What agents read before they work" />
          {error && <ErrorDisplay error={error} />}
        </>
      }
      renderItem={renderItem}
    />
  );
};

// The workspace's memories the viewer may read, read-only: writing and publishing stay on the web.
export const MemoriesScreen = () => {
  const { data: memories, error, isPending } = useFetchMemories();
  const listed = memories && memories.length > 0;
  return (
    <Screen title="Memories">
      {!listed && (
        <ScreenFill>
          <RecordTitle title="Memories" />
          {isPending && <Skeleton message="Loading memories" mark={0} sub />}
          {error && <ErrorDisplay error={error} notFound="You can't read this workspace's memories." />}
          {memories && <EmptyState icon={Brain} title="No memories yet" message="They are written on the web or by agents." />}
        </ScreenFill>
      )}
      {listed && <MemoriesFeed memories={memories} error={error} />}
    </Screen>
  );
};
