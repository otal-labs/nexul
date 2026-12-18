import Trash2 from "lucide-react-native/icons/trash-2";
import { FlatList, View } from "react-native";

import { DocTrashRow } from "@/components/docs/DocTrashRow";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { RefreshList } from "@/components/RefreshList";
import { ScreenHeader } from "@/components/ScreenHeader";
import { useFetchDocTrash } from "@/hooks/DocTrashHooks";
import { useFetchProjects } from "@/hooks/ProjectHooks";

const keep = "Deleted docs wait here for 30 days, whole, then are deleted for good.";

// A project's deleted docs, newest first, each with Restore and Delete for good.
export const DocTrashScreen = ({ projectId }: { projectId: string }) => {
  const { data: projects } = useFetchProjects();
  const project = projects?.find((p) => p.id === projectId);
  const { data, error, isPending, isRefetching, refetch } = useFetchDocTrash(projectId);
  const header = <ScreenHeader eyebrow={project?.name} title="Trash" meta={keep} />;
  const items = data?.items;
  const listed = items && items.length > 0;
  return (
    <View className="flex-1 bg-background">
      {!listed && header}
      {isPending && <LoadingDisplay message="Loading the trash" />}
      {error && <ErrorDisplay error={error} />}
      {items && items.length === 0 && <EmptyState icon={Trash2} title="The trash is empty" message="Docs deleted in this project wait here for 30 days." />}
      {listed && (
        <FlatList
          data={items}
          keyExtractor={(doc) => doc.id}
          ListHeaderComponent={header}
          contentContainerClassName="pb-6"
          renderItem={({ item }) => <DocTrashRow doc={item} />}
          refreshControl={<RefreshList refreshing={isRefetching} onRefresh={() => void refetch()} />}
        />
      )}
    </View>
  );
};
