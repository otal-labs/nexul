import { useLocalSearchParams } from "expo-router";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { ProjectRevokedGate } from "@/components/project/ProjectRevokedGate";
import { ReleaseFeed } from "@/components/release/ReleaseFeed";
import { Screen, ScreenFill } from "@/components/screen/Screen";
import { RecordSkeleton } from "@/components/Skeleton";
import { useFetchRelease } from "@/hooks/ReleaseHooks";

// A release and the tickets of it the viewer may open; a ticket in a project they cannot read is neither shown nor counted.
export const ReleaseScreen = () => {
  const { id } = useLocalSearchParams<{ id: string }>();
  const { data: release, error, isPending } = useFetchRelease(id);

  return (
    <ProjectRevokedGate projectId={release?.project_id}>
      <Screen title={release?.name ?? "Release"}>
        {!release && (
          <ScreenFill>
            {isPending && <RecordSkeleton message="Loading the release" />}
            {error && <ErrorDisplay error={error} notFound="This release doesn't exist or you can't open it." />}
          </ScreenFill>
        )}
        {release && <ReleaseFeed release={release} error={error} />}
      </Screen>
    </ProjectRevokedGate>
  );
};
