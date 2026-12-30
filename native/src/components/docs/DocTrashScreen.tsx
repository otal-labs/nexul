import { LegendList } from "@legendapp/list/react-native";

import { DocTrashRow } from "@/components/docs/DocTrashRow";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { RefreshList } from "@/components/RefreshList";
import { PlaceNote } from "@/components/screen/PlaceNote";
import { Screen, ScreenFill, useScreenList } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { Trash2 } from "@/components/ui/glyphs";
import { useFetchDocTrash } from "@/hooks/DocTrashHooks";
import { Text } from "@/components/ui/text";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import type { TrashedDoc } from "@/models/Doc";

const keep = "Deleted docs wait here for 30 days, whole, then are deleted for good.";

const trashRow = ({ item }: { item: TrashedDoc }) => <DocTrashRow doc={item} />;

const Trash = ({ projectId }: { projectId: string }) => {
  const { progressViewOffset, ...list } = useScreenList();
  const { data: projects } = useFetchProjects();
  const project = projects?.find((p) => p.id === projectId);
  const { data, error, isPending, isRefetching, refetch } = useFetchDocTrash(projectId);
  const items = data?.items;
  const header = (
    <>
      <PlaceNote parts={[project?.name]} />
      {items && items.length > 0 && <Text className="px-5 pb-3 text-row text-muted-foreground">{keep}</Text>}
      {error && <ErrorDisplay error={error} />}
    </>
  );
  return (
    <>
      {!(items && items.length > 0) && (
        <ScreenFill>
          {header}
          {isPending && <Skeleton message="Loading the trash" sub />}
          {items && <EmptyState icon={Trash2} title="The trash is empty" message="Docs deleted in this project wait here for 30 days." />}
        </ScreenFill>
      )}
      {items && items.length > 0 && (
        <LegendList
          {...list}
          className="flex-1"
          data={items}
          keyExtractor={(doc) => doc.id}
          estimatedItemSize={150}
          ListHeaderComponent={header}
          renderItem={trashRow}
          refreshControl={<RefreshList refreshing={isRefetching} onRefresh={() => void refetch()} progressViewOffset={progressViewOffset} />}
        />
      )}
    </>
  );
};

// A project's deleted docs, newest first, each with Restore and Delete for good.
export const DocTrashScreen = ({ projectId }: { projectId: string }) => (
  <Screen place title="Trash">
    <Trash projectId={projectId} />
  </Screen>
);
