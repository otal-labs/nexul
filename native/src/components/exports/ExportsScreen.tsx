import { LegendList } from "@legendapp/list/react-native";
import { useCallback } from "react";

import type { Export } from "@nexul/client-core/exports";

import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { ExportRow } from "@/components/exports/ExportRow";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenFill, useScreenList } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { FileArchive } from "@/components/ui/glyphs";
import { Text } from "@/components/ui/text";
import { useFetchExports } from "@/hooks/ExportHooks";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useSelectedWorkspace } from "@/hooks/WorkspaceHooks";
import { useSessionStore } from "@/stores/sessionStore";

const title = <RecordTitle title="Exports" meta="A project's tickets, docs and files as one zip" />;

const ExportFeed = ({ exports }: { exports: Export[] }) => {
  const workspace = useSelectedWorkspace();
  const host = useSessionStore((s) => s.host);
  const { data: projects } = useFetchProjects();
  const { progressViewOffset: _pull, ...list } = useScreenList();
  const webPage = host && workspace ? `${host}/${workspace.slug}/configuration/export` : null;
  const renderItem = useCallback(
    ({ item }: { item: Export }) => <ExportRow item={item} project={projects?.find((p) => p.id === item.project_id)?.name ?? "A project"} webPage={webPage} />,
    [projects, webPage],
  );
  return (
    <LegendList
      {...list}
      className="flex-1"
      data={exports}
      keyExtractor={(e) => e.id}
      estimatedItemSize={76}
      ListHeaderComponent={title}
      ListFooterComponent={<Text className="px-5 py-3 text-row text-muted-foreground">Starting an export and downloading its zip happen on the web.</Text>}
      renderItem={renderItem}
    />
  );
};

// The workspace's latest exports and how each stands; starting one and saving its zip stay on the web.
export const ExportsScreen = () => {
  const { data, error, isPending } = useFetchExports();
  const listed = !!data && data.length > 0;
  return (
    <Screen title="Exports">
      {!listed && (
        <ScreenFill>
          {title}
          {isPending && <Skeleton message="Loading exports" mark={38} sub />}
          {error && <ErrorDisplay error={error} notFound="You can't export this workspace's projects." />}
          {data && !error && <EmptyState icon={FileArchive} title="No exports yet" message="Start one on the web, under Configuration, Export. Its zip is downloaded there too." />}
        </ScreenFill>
      )}
      {listed && <ExportFeed exports={data} />}
    </Screen>
  );
};
