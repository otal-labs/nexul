import { useParams } from "react-router";

import { ListDetailLayout } from "@/components/listpane/ListDetailLayout";
import { NoProjectsState } from "@/components/project/NoProjectsState";
import { ReleaseDetailPane } from "@/components/release/ReleaseDetailPane";
import { ReleasesListPane } from "@/components/release/ReleasesListPane";
import { ReleasesPlaceholder } from "@/components/release/ReleasesPlaceholder";
import { useSidebarProject } from "@/hooks/useSidebarProject";

// The sidebar's project's releases beside the open one.
export const ReleasesPage = () => {
  const { releaseId } = useParams();
  const { projects, current } = useSidebarProject();

  return (
    <div className="h-full">
      {projects && projects.length === 0 && (
        <div className="p-6">
          <NoProjectsState message="Every release belongs to a project. Create one to start." />
        </div>
      )}
      {current && (
        <ListDetailLayout
          hasSelection={!!releaseId}
          stableGutter
          list={<ReleasesListPane project={current} selectedId={releaseId} />}
          placeholder={<ReleasesPlaceholder project={current} />}
          detail={<ReleaseDetailPane key={releaseId} releaseId={releaseId} project={current} />}
        />
      )}
    </div>
  );
};
