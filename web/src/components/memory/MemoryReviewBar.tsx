import { ShieldCheckIcon } from "lucide-react";

import { ActionSwitch } from "@/components/action/ActionSwitch";
import { useMemoryReview, useSetMemoryReview } from "@/hooks/MemoryHistoryHooks";
import { useActionState } from "@/hooks/useActionState";
import type { Memory } from "@/models/Memory";

interface MemoryReviewBarProps {
  projectId: string;
  memories: Memory[];
}

// Only someone who may publish sees the switch and the drafts waiting; with review off, drafts left from before still wait.
export const MemoryReviewBar = ({ projectId, memories }: MemoryReviewBarProps) => {
  const publisher = useActionState({ permission: "memories:publish", projectId }).state === "live";
  const { data: review } = useMemoryReview(publisher ? projectId : "");
  const setReview = useSetMemoryReview(projectId);
  const waiting = memories.filter((m) => m.unpublished_changes).length;
  if (!publisher || !review) return null;

  return (
    <div className="mx-3 mb-2 space-y-1 text-row">
      <label className="flex items-center gap-2 text-foreground" title="Agents' changes and changes by people who can't publish wait for you">
        <ShieldCheckIcon className="size-3.5 text-muted-foreground" aria-hidden />
        <span className="flex-1">Review memory changes</span>
        <ActionSwitch
          permission="memories:publish"
          projectId={projectId}
          verb="turn memory review on or off"
          size="sm"
          checked={review.review_required}
          onCheckedChange={(checked) => setReview.mutate(checked)}
          aria-label="Review memory changes"
        />
      </label>
      {waiting > 0 && (
        <p data-testid="memory-drafts-waiting" className="inline-flex items-center gap-1.5 text-muted-foreground">
          <span className="size-1.5 shrink-0 rounded-full bg-warning" aria-hidden />
          {waiting === 1 ? "1 memory waits to be published" : `${waiting} memories wait to be published`}
        </p>
      )}
    </div>
  );
};
