import type { MemoryProposal } from "@nexul/client-core/memoryProposal";

import { MemoryProposalCard } from "@/components/memory/MemoryProposalCard";

interface MemoryProposalsFeedProps {
  proposals: MemoryProposal[];
}

export const MemoryProposalsFeed = ({ proposals }: MemoryProposalsFeedProps) => (
  <div className="space-y-3">
    {proposals.map((proposal) => (
      <MemoryProposalCard key={proposal.id} proposal={proposal} />
    ))}
  </div>
);
