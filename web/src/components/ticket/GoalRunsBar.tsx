import { useState } from "react";

import { PlayIcon } from "lucide-react";

import { ActionButton } from "@/components/action/ActionButton";
import { GoalRunsDialog } from "@/components/ticket/GoalRunsDialog";
import { Switch } from "@/components/ui/switch";
import { useSetGoalOptIn, useWithdrawGoal } from "@/hooks/GoalRunHooks";
import { useFetchAssignablePlays } from "@/hooks/PlayHooks";
import type { GoalRuns } from "@/models/GoalRuns";
import type { Ticket } from "@/models/Ticket";
import { useWorkspaceStore } from "@/stores/workspaceStore";

interface GoalRunsBarProps {
  ticket: Ticket;
  goal: GoalRuns;
}

// Under a split goal's sub-tickets: approve running them, change or withdraw that, and the viewer's own standing yes.
export const GoalRunsBar = ({ ticket, goal }: GoalRunsBarProps) => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data: plays } = useFetchAssignablePlays(workspaceId, ticket.project_id);
  const withdraw = useWithdrawGoal(ticket.id);
  const optIn = useSetGoalOptIn(ticket.id);
  const [editing, setEditing] = useState(false);
  const approval = goal.approval;
  const play = plays?.find((p) => p.id === approval?.play_id);
  if (!plays || (plays.length === 0 && !approval)) return null;

  return (
    <div className="space-y-1.5 px-2 text-xs text-muted-foreground">
      {approval && (
        <p>
          Running with {play?.label ?? "a play you can't see"}, {approval.max_parallel} at once
        </p>
      )}
      <div className="flex flex-wrap gap-1.5">
        <ActionButton
          permission="tickets:write"
          projectId={ticket.project_id}
          verb="run a goal's sub-tickets"
          variant="outline"
          size="sm"
          className="h-7 text-xs"
          {...(!approval && { icon: PlayIcon })}
          onClick={() => setEditing(true)}
        >
          {approval ? "Change" : "Run the sub-tickets"}
        </ActionButton>
        {approval && (
          <ActionButton
            permission="tickets:write"
            projectId={ticket.project_id}
            verb="withdraw this approval"
            variant="outline"
            size="sm"
            className="h-7 text-xs"
            title="Starts no more runs and cancels the queued ones; a run already going goes on"
            disabled={withdraw.isPending}
            onClick={() => withdraw.mutate(undefined)}
          >
            Withdraw
          </ActionButton>
        )}
      </div>
      {approval && play && (
        <label htmlFor="goal-opt-in" className="flex items-center justify-between gap-2 py-1">
          <span>Always run {play.label} on my computer for sub-tickets I develop</span>
          <Switch id="goal-opt-in" checked={goal.opted_in} disabled={optIn.isPending} onCheckedChange={(on) => optIn.mutate({ play_id: play.id, on })} />
        </label>
      )}
      {editing && <GoalRunsDialog goalId={ticket.id} approval={approval} plays={plays} onClose={() => setEditing(false)} />}
    </div>
  );
};
