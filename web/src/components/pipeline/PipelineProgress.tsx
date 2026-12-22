import { useState } from "react";

import { pipelineOpen, type PipelineRun } from "@nexul/client-core/pipelines";

import { ActionButton } from "@/components/action/ActionButton";
import { PipelineStepRow } from "@/components/pipeline/PipelineStepRow";
import { SendBackDialog } from "@/components/pipeline/SendBackDialog";
import { Button } from "@/components/ui/button";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useCancelPipeline, useDecideGate, useResumePipeline } from "@/hooks/PipelineHooks";
import { useFetchPlayQueue } from "@/hooks/PlayQueueHooks";
import { usePersonNamer } from "@/hooks/usePersonNamer";
import { waitingRuns } from "@/utils/PlayQueueUtility";

interface PipelineProgressProps {
  run: PipelineRun;
  projectId: string;
}

const stateLine = (run: PipelineRun, starter: string) => {
  if (run.state === "done") return "Done";
  if (run.state === "cancelled") return run.reason ? `Cancelled: ${run.reason}` : "Cancelled";
  return `Runs on ${starter === "you" ? "your" : `${starter}'s`} computer`;
};

// One pipeline on a ticket: every step with where it stands, and what the viewer may do about the one it is at.
export const PipelineProgress = ({ run, projectId }: PipelineProgressProps) => {
  const { data: me } = useFetchMe();
  const nameOf = usePersonNamer();
  const decide = useDecideGate(run);
  const resume = useResumePipeline(run);
  const cancel = useCancelPipeline(run);
  const { data: queue } = useFetchPlayQueue("ticket", run.state === "running" ? run.ticket_id : "");
  const queued = waitingRuns(queue).find((it) => it.person_id === run.person_id && it.play_id === run.steps[run.step]?.play_id);
  const [sendingBack, setSendingBack] = useState(false);
  const mine = me?.user.id === run.person_id;
  const busy = decide.isPending || resume.isPending || cancel.isPending;

  return (
    <div className="space-y-2 px-2">
      <div className="text-xs">
        <p className="font-medium text-foreground">{run.name}</p>
        <p className="text-muted-foreground">{stateLine(run, mine ? "you" : nameOf(run.person_id))}</p>
      </div>
      <ol aria-label={`Steps of ${run.name}`} className="space-y-1.5">
        {run.steps.map((step, i) => (
          // A pipeline's steps never move while it is on a ticket.
          <PipelineStepRow key={i} run={run} step={step} index={i} queued={i === run.step ? queued : undefined} />
        ))}
      </ol>
      {pipelineOpen(run) && (
        <div className="flex flex-wrap gap-1.5">
          {run.can_decide && (
            <Button size="sm" className="h-7 text-xs" disabled={busy} onClick={() => decide.mutate({ approve: true })}>
              Approve
            </Button>
          )}
          {run.can_decide && run.steps.slice(0, run.step).some((s) => s.kind === "play") && (
            <Button variant="outline" size="sm" className="h-7 text-xs" disabled={busy} onClick={() => setSendingBack(true)}>
              Send back
            </Button>
          )}
          {run.state === "stopped" && mine && (
            <Button size="sm" className="h-7 text-xs" disabled={busy} onClick={() => resume.mutate(undefined)}>
              Run it again on my computer
            </Button>
          )}
          <ActionButton
            permission="tickets:write"
            projectId={projectId}
            answer={mine ? { allowed: true, source: { sentence: "" } } : undefined}
            verb="cancel this pipeline"
            variant="ghost"
            size="sm"
            className="h-7 text-xs"
            title="Starts nothing more; a run already going goes on"
            disabled={busy}
            onClick={() => cancel.mutate(undefined)}
          >
            Cancel pipeline
          </ActionButton>
        </div>
      )}
      {sendingBack && <SendBackDialog run={run} pending={decide.isPending} onSend={(to, note) => decide.mutate({ approve: false, to, note }, { onSuccess: () => setSendingBack(false) })} onClose={() => setSendingBack(false)} />}
    </div>
  );
};
