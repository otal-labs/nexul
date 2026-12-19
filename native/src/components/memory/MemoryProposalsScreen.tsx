import Lightbulb from "lucide-react-native/icons/lightbulb";
import { FlatList, View } from "react-native";

import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { MemoryProposalCard } from "@/components/memory/MemoryProposalCard";
import { RefreshList } from "@/components/RefreshList";
import { ScreenHeader } from "@/components/ScreenHeader";
import { useFetchMemoryProposals } from "@/hooks/MemoryProposalHooks";
import { useFetchProjects } from "@/hooks/ProjectHooks";

// A project's lessons still waiting for a decision, the screen a memory.proposed notice opens.
export const MemoryProposalsScreen = ({ projectId }: { projectId: string }) => {
  const { data: projects } = useFetchProjects();
  const project = projects?.find((p) => p.id === projectId);
  const { data, error, isPending, isRefetching, refetch } = useFetchMemoryProposals(projectId);
  const header = <ScreenHeader eyebrow={project?.name} title="Proposed memories" meta="No agent reads a proposal until you accept it." />;
  const listed = data && data.length > 0;
  return (
    <View className="flex-1 bg-background">
      {!listed && header}
      {isPending && <LoadingDisplay message="Loading the proposed memories" />}
      {error && <ErrorDisplay error={error} notFound="This project is gone or no longer shared with you." />}
      {data && data.length === 0 && (
        <EmptyState icon={Lightbulb} title="Nothing waits for a decision" message="Every proposal here was accepted, dismissed or expired." />
      )}
      {listed && (
        <FlatList
          data={data}
          keyExtractor={(proposal) => proposal.id}
          ListHeaderComponent={header}
          contentContainerClassName="gap-3 px-4 pb-6"
          renderItem={({ item }) => <MemoryProposalCard proposal={item} />}
          refreshControl={<RefreshList refreshing={isRefetching} onRefresh={() => void refetch()} />}
        />
      )}
    </View>
  );
};
