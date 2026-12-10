import { Lightbulb } from "lucide-react";

import { Container } from "@/components/Container";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { MemoryProposalsFeed } from "@/components/memory/MemoryProposalsFeed";
import { useFetchMemoryProposals } from "@/hooks/MemoryProposalHooks";
import type { Notification } from "@/models/Notification";

// The notice's id is the project's: it shows every proposal still open there, so one decision clears it from the list.
export const MemoryProposalsNoticeDetail = ({ notification }: { notification: Notification }) => {
  const { data: proposals, error, isPending } = useFetchMemoryProposals(notification.subject_id, true);
  return (
    <Container className="space-y-4 py-6">
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} title="Couldn't load the proposed memories." />}
      {proposals && proposals.length === 0 && (
        <EmptyState icon={Lightbulb} title="Nothing waits for a decision" message="Every proposal here was accepted, dismissed or expired." />
      )}
      {proposals && proposals.length > 0 && (
        <>
          <div>
            <h2 className="text-base font-semibold">Proposed memories</h2>
            <p className="text-sm text-muted-foreground">No agent reads a proposal until you accept it.</p>
          </div>
          <MemoryProposalsFeed proposals={proposals} />
        </>
      )}
    </Container>
  );
};
