import { LegendList } from "@legendapp/list/react-native";

import type { MemoryProposal } from "@nexul/client-core/memoryProposal";
import { projectPermissions } from "@nexul/client-core/permissions";

import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { MemoryProposalCard } from "@/components/memory/MemoryProposalCard";
import { RefreshList } from "@/components/RefreshList";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenFill, useScreenList } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { Lightbulb } from "@/components/ui/glyphs";
import { useFetchMemoryProposals } from "@/hooks/MemoryProposalHooks";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useFetchMyRole } from "@/hooks/WorkspaceHooks";

const proposalCard = ({ item }: { item: MemoryProposal }) => <MemoryProposalCard proposal={item} />;

const Proposals = ({ projectId }: { projectId: string }) => {
  const { progressViewOffset, ...list } = useScreenList();
  const { data: projects } = useFetchProjects();
  const project = projects?.find((p) => p.id === projectId);
  const { data: me, isFetched } = useFetchMyRole();
  const roleKnown = !!me || isFetched;
  const mayDecide = roleKnown && projectPermissions(me, projectId).includes("memories:write");
  const { data, error, isPending, isRefetching, refetch } = useFetchMemoryProposals(projectId, mayDecide);
  const header = (
    <>
      <RecordTitle eyebrow={project?.name} title="Proposed memories" meta="No agent reads a proposal until you accept it." />
      {error && <ErrorDisplay error={error} notFound="This project is gone or no longer shared with you." />}
    </>
  );
  const listed = data && data.length > 0;
  return (
    <>
      {!listed && (
        <ScreenFill>
          {header}
          {roleKnown && !mayDecide && (
            <EmptyState icon={Lightbulb} title="Not yours to decide" message="Only people who may write this project's memories see its proposed memories." />
          )}
          {(!roleKnown || (mayDecide && isPending)) && <Skeleton message="Loading the proposed memories" mark={0} sub />}
          {data && <EmptyState icon={Lightbulb} title="Nothing waits for a decision" message="Every proposal here was accepted, dismissed or expired." />}
        </ScreenFill>
      )}
      {listed && (
        <LegendList
          {...list}
          className="flex-1"
          data={data}
          keyExtractor={(proposal) => proposal.id}
          estimatedItemSize={320}
          ListHeaderComponent={header}
          renderItem={proposalCard}
          refreshControl={<RefreshList refreshing={isRefetching} onRefresh={() => void refetch()} progressViewOffset={progressViewOffset} />}
        />
      )}
    </>
  );
};

// A project's lessons still waiting for a decision, the screen a memory.proposed notice opens.
export const MemoryProposalsScreen = ({ projectId }: { projectId: string }) => (
  <Screen title="Proposed memories">
    <Proposals projectId={projectId} />
  </Screen>
);
