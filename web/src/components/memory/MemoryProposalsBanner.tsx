import { useState } from "react";
import { Lightbulb } from "lucide-react";

import { MemoryProposalsFeed } from "@/components/memory/MemoryProposalsFeed";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { useFetchMemoryProposals } from "@/hooks/MemoryProposalHooks";
import { useActionState } from "@/hooks/useActionState";

interface MemoryProposalsBannerProps {
  projectId: string;
}

// Shown only to people who may write memories, the ones who decide; everyone else never asks for proposals.
export const MemoryProposalsBanner = ({ projectId }: MemoryProposalsBannerProps) => {
  const [open, setOpen] = useState(false);
  const decides = useActionState({ permission: "memories:write", projectId }).state === "live";
  const { data: proposals } = useFetchMemoryProposals(projectId, decides);
  const count = proposals?.length ?? 0;

  return (
    <>
      {count > 0 && (
        <div role="status" className="mx-3 mb-2 flex flex-wrap items-center gap-x-3 gap-y-2 rounded-lg border border-border bg-card px-3 py-2.5">
          <Lightbulb className="size-4 shrink-0 text-info" aria-hidden />
          <p className="min-w-0 flex-1 basis-40 text-sm">
            {count === 1 ? "1 lesson from a failure waits" : `${count} lessons from failures wait`} for your review.
          </p>
          <Button size="sm" variant="outline" onClick={() => setOpen(true)}>
            Review
          </Button>
        </div>
      )}
      <Dialog open={open && count > 0} onOpenChange={setOpen}>
        <DialogContent className="max-h-[85dvh] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>Proposed memories</DialogTitle>
            <DialogDescription>No agent reads a proposal until you accept it.</DialogDescription>
          </DialogHeader>
          {proposals && <MemoryProposalsFeed proposals={proposals} />}
        </DialogContent>
      </Dialog>
    </>
  );
};
