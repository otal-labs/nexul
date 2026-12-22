import { Container } from "@/components/Container";
import { DetailErrorDisplay } from "@/components/DetailErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ReleaseActions } from "@/components/release/ReleaseActions";
import { ReleaseTicketsSection } from "@/components/release/ReleaseTicketsSection";
import { ReleaseStateMark } from "@/components/release/ReleaseStateMark";
import { PageHeader } from "@/components/PageHeader";
import { useFetchRelease } from "@/hooks/ReleaseHooks";
import type { Project } from "@/models/Project";
import { isMissing } from "@/utils/isMissing";

interface ReleaseDetailPaneProps {
  releaseId: string | undefined;
  project: Project;
}

export const ReleaseDetailPane = ({ releaseId, project }: ReleaseDetailPaneProps) => {
  const { data: release, error, isPending } = useFetchRelease(releaseId);
  return (
    <Container className="py-8 sm:pr-3.5">
      {isPending && <LoadingDisplay />}
      {error && <DetailErrorDisplay error={error} />}
      {release && !isMissing(error) && (
        <div className="mx-auto w-full max-w-5xl space-y-6">
          <PageHeader
            title={release.name}
            meta={
              <>
                <ReleaseStateMark state={release.state} />
                {release.date && <span className="font-mono text-xs tabular-nums">{release.date}</span>}
                {release.archived && <span className="text-xs">Archived</span>}
                <span className="text-xs">{project.name}</span>
              </>
            }
            actions={<ReleaseActions release={release} />}
          />
          <ReleaseTicketsSection release={release} />
        </div>
      )}
    </Container>
  );
};
