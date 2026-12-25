import { claimTitle, type TicketClaim } from "@nexul/client-core/ticketClaim";
import { runDoing } from "@nexul/client-core/trail";
import { useState } from "react";

import { InlineNotice } from "@/components/InlineNotice";
import { TrailDetail } from "@/components/play/TrailDetail";
import { Button } from "@/components/ui/button";
import { useActiveTrail } from "@/hooks/TrailHooks";
import { useMemberNamer } from "@/hooks/PeopleHooks";
import type { PlayType } from "@/models/Play";
import { usePlayRunStore } from "@/stores/playRunStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { formatRelativeTime } from "@/utils/TimeUtility";

interface ActiveRunLineProps {
  targetType: Extract<PlayType, "ticket" | "doc">;
  targetId: string;
  // A ticket's live claim, shown when no run is on it: an agent on a paired computer holds a ticket without a run.
  claim?: TicketClaim | undefined;
}

// Sits where the person types: a run's save replaces the body, so who runs it and since when belongs beside the text.
export const ActiveRunLine = ({ targetType, targetId, claim }: ActiveRunLineProps) => {
  const trail = useActiveTrail(targetType, targetId);
  const doing = usePlayRunStore((s) => {
    const run = trail && (s.frames[trail.id] ?? trail);
    return run && runDoing(run.state, run.question, targetType);
  });
  const memberName = useMemberNamer(useWorkspaceStore((s) => s.selectedWorkspaceId));
  const [open, setOpen] = useState(false);
  if (!trail && claim?.until) return <InlineNotice tone="info" title={claimTitle(claim)} />;
  if (!trail) return null;
  return (
    <>
      <InlineNotice tone="info" title={`${trail.play_label} ${doing}`}>
        <span className="flex flex-wrap items-center gap-x-2">
          <span>
            Run started by {memberName(trail.starter_id)} {formatRelativeTime(trail.started_at)}
          </span>
          <Button variant="link" size="sm" className="h-auto p-0" onClick={() => setOpen(true)}>
            Open the run
          </Button>
        </span>
      </InlineNotice>
      <TrailDetail trailId={open ? trail.id : null} onClose={() => setOpen(false)} />
    </>
  );
};
