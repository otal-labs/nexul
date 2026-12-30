import { useRouter } from "expo-router";
import { useCallback } from "react";

import { DocsFeed } from "@/components/docs/DocsFeed";
import { DocTrashLink } from "@/components/docs/DocTrashLink";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenFill } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { CapsuleButton } from "@/components/ui/capsule";
import { ChevronsUpDown, FileText } from "@/components/ui/glyphs";
import { useFetchDocFolders } from "@/hooks/DocFolderHooks";
import { docQuery, useFetchDocsByProject } from "@/hooks/DocHooks";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useReadAhead } from "@/lib/readAhead";
import type { DocListItem } from "@/models/Doc";
import { effectiveProject } from "@/models/Project";
import { useDocsProjectStore } from "@/stores/docsProjectStore";

const countLine = (n: number) => `${n} ${n === 1 ? "doc" : "docs"}`;

export const DocsListScreen = () => {
  const router = useRouter();
  const selectedProjectId = useDocsProjectStore((s) => s.selectedProjectId);
  const { data: projects, error: projectsError, isPending: projectsPending } = useFetchProjects();
  const activeProject = effectiveProject(projects, selectedProjectId);
  const activeProjectId = activeProject?.id;
  const { data: docs, error: docsError, isPending: docsPending, isRefetching, refetch } = useFetchDocsByProject(activeProjectId);
  const { data: folders } = useFetchDocFolders(activeProjectId);
  const readAhead = useReadAhead();

  const onSelect = useCallback(
    (doc: DocListItem) => {
      readAhead(docQuery.options(doc.id));
      router.push(`/more/docs/${doc.id}`);
    },
    [readAhead, router],
  );

  const error = projectsError ?? docsError;
  const listed = activeProjectId && docs && docs.length > 0;
  const header = (
    <>
      <RecordTitle title="Docs" eyebrow={activeProject?.name} meta={listed ? countLine(docs.length) : undefined} />
      {error && <ErrorDisplay error={error} />}
    </>
  );

  return (
    <Screen
      title={activeProject ? `${activeProject.name} docs` : "Docs"}
      actions={projects && projects.length > 1 && <CapsuleButton icon={ChevronsUpDown} label="Change project" onPress={() => router.push("/more/docs/pick-project")} />}
    >
      {!listed && (
        <ScreenFill>
          {header}
          {(projectsPending || (activeProjectId && docsPending)) && <Skeleton message="Loading docs" />}
          {projects && projects.length === 0 && <EmptyState icon={FileText} title="No projects yet" message="Docs live in a project; projects are created on the web." />}
          {activeProjectId && docs && <EmptyState icon={FileText} title="No docs yet" message="Docs written on the web for this project show up here." />}
          {activeProjectId && docs && <DocTrashLink projectId={activeProjectId} />}
        </ScreenFill>
      )}
      {listed && (
        <DocsFeed
          docs={docs}
          folders={folders}
          header={header}
          footer={<DocTrashLink projectId={activeProjectId} />}
          refreshing={isRefetching}
          onRefresh={() => void refetch()}
          onSelect={onSelect}
        />
      )}
    </Screen>
  );
};
