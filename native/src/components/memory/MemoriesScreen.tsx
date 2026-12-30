import { LegendList } from "@legendapp/list/react-native";
import { useRouter } from "expo-router";
import { memo, useCallback, useMemo } from "react";
import { View } from "react-native";

import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Row } from "@/components/Row";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenFill, useScreenList } from "@/components/screen/Screen";
import { SectionHead } from "@/components/SectionHead";
import { Skeleton } from "@/components/Skeleton";
import { Brain } from "@/components/ui/glyphs";
import { Text } from "@/components/ui/text";
import { useFetchMemories } from "@/hooks/MemoryHooks";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useSelectedWorkspace } from "@/hooks/WorkspaceHooks";
import type { Memory } from "@/models/Memory";
import type { Project } from "@/models/Project";

interface MemoryRowProps {
  memory: Memory;
  onOpen: (id: string) => void;
}

// The amber dot marks a memory whose saved text agents don't read yet, as on the web's list.
const MemoryRow = memo(({ memory, onOpen }: MemoryRowProps) => (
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
    trailing={memory.unpublished_changes && <View className="size-2 rounded-full bg-warning-mark" />}
    onPress={() => onOpen(memory.id)}
  />
));
MemoryRow.displayName = "MemoryRow";

type MemoryListRow = { head: string; key: string; count: number } | { memory: Memory };

// Each project's memories under its name, in the order the server lists them.
const memoryRows = (memories: Memory[], projects: Project[] | undefined): MemoryListRow[] => {
  const byProject = new Map<string, Memory[]>();
  for (const memory of memories) byProject.set(memory.project_id, [...(byProject.get(memory.project_id) ?? []), memory]);
  return [...byProject].flatMap(([id, own]): MemoryListRow[] => [
    { head: projects?.find((p) => p.id === id)?.name ?? "Project", key: id, count: own.length },
    ...own.map((memory) => ({ memory })),
  ]);
};

const MemoriesFeed = ({ memories, error }: { memories: Memory[]; error: Error | null }) => {
  const router = useRouter();
  const { progressViewOffset: _, ...list } = useScreenList();
  const workspace = useSelectedWorkspace();
  const { data: projects } = useFetchProjects();
  const rows = useMemo(() => memoryRows(memories, projects), [memories, projects]);
  const open = useCallback((id: string) => router.push(`/more/memories/${id}`), [router]);
  const renderItem = useCallback(
    ({ item, index }: { item: MemoryListRow; index: number }) => (
      <>
        {"head" in item && <SectionHead ruled={index > 0} trailing={String(item.count)}>{item.head}</SectionHead>}
        {"memory" in item && <MemoryRow memory={item.memory} onOpen={open} />}
      </>
    ),
    [open],
  );
  return (
    <LegendList
      {...list}
      className="flex-1"
      data={rows}
      keyExtractor={(row) => ("head" in row ? `head-${row.key}` : row.memory.id)}
      getItemType={(row) => ("head" in row ? "head" : "memory")}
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
