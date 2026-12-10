import { MemoryProposalCard } from "@/components/memory/MemoryProposalCard";
import type { MemoryProposal } from "@/models/MemoryProposal";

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
