import { useLocalSearchParams } from "expo-router";

import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { ProjectRevokedGate } from "@/components/project/ProjectRevokedGate";
import { ReleasesFeed } from "@/components/release/ReleasesFeed";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenFill } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { Package } from "@/components/ui/glyphs";
import { useFetchProject } from "@/hooks/ProjectHooks";
import { useFetchReleases } from "@/hooks/ReleaseHooks";

const countLine = (total: number) => `${total} ${total === 1 ? "release" : "releases"}`;

// A project's releases, newest first as the server orders them; adding and changing one stays on the web.
export const ReleasesScreen = () => {
  const { projectId } = useLocalSearchParams<{ projectId: string }>();
  const { data: project } = useFetchProject(projectId);
  const { data, error, isPending } = useFetchReleases(projectId);

  return (
    <ProjectRevokedGate projectId={projectId}>
      <Screen title="Releases">
        {(!data || data.items.length === 0) && (
          <ScreenFill>
            <RecordTitle eyebrow={project?.name} title="Releases" />
            {isPending && <Skeleton message="Loading releases" />}
            {error && !data && <ErrorDisplay error={error} notFound="This project doesn't exist or you can't open it." />}
            {data && <EmptyState icon={Package} title="No releases yet" message="Releases added on the web show here." />}
          </ScreenFill>
        )}
        {data && data.items.length > 0 && (
          <ReleasesFeed
            releases={data.items}
            header={
              <>
                <RecordTitle eyebrow={project?.name} title="Releases" meta={countLine(data.total)} />
                {error && <ErrorDisplay error={error} />}
              </>
            }
          />
        )}
      </Screen>
    </ProjectRevokedGate>
  );
};
