import { Suspense, useEffect } from "react";
import { Navigate, useLocation, useParams } from "react-router";

import { DocsBrowser } from "@/components/doc/DocsBrowser";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { NoProjectsState } from "@/components/project/NoProjectsState";
import { useFetchDoc, useFetchDocsByProject } from "@/hooks/DocHooks";
import { useOpenDoc } from "@/hooks/useOpenDoc";
import { useSidebarProject } from "@/hooks/useSidebarProject";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { docPath, projectTokenById } from "@/models/Project";
import { DocPage } from "@/pageChunks";

// The URL already names the doc, so its reads and the editor's code start with the page, not after the list beside it.
const OpenDocEarly = ({ docId }: { docId: string }) => {
  useOpenDoc(docId);
  useEffect(() => void DocPage.preload(), []);
  return null;
};

// The sidebar's project's docs beside the open one; a bare /docs/:docId link moves to its project's URL, keeping its ?view=.
export const DocsPage = () => {
  const { projectToken, docId } = useParams();
  const { projects, current } = useSidebarProject();
  const wsPath = useWorkspacePath();
  const { search } = useLocation();
  const { data: docs, error, isPending } = useFetchDocsByProject(current?.id ?? "");
  const { data: bareDoc } = useFetchDoc(projectToken ? undefined : docId);

  return (
    <div className="h-full">
      {docId && <OpenDocEarly docId={docId} />}
      {bareDoc && projects && <Navigate replace to={wsPath(docPath(projectTokenById(projects, bareDoc.project_id), bareDoc.id)) + search} />}
      {projects && projects.length === 0 && (
        <div className="p-6">
          <NoProjectsState message="Every doc belongs to a project. Create one to start writing." />
        </div>
      )}
      {current && isPending && <LoadingDisplay label="Loading docs…" />}
      {error && <ErrorDisplay error={error} title="Couldn't load docs." />}
      {current && docs && (
        <DocsBrowser
          docs={docs}
          project={current}
          selectedId={docId}
          detail={
            <Suspense fallback={<LoadingDisplay />}>
              <DocPage key={docId} />
            </Suspense>
          }
        />
      )}
    </div>
  );
};
