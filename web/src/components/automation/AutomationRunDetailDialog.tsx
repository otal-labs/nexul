import { formatDurationMs } from "@nexul/client-core/duration";

import { AutomationRunLogView } from "@/components/automation/AutomationRunLogView";
import { AutomationRunOutcomeBadge } from "@/components/automation/AutomationRunOutcomeBadge";
import { AutomationRunStepList } from "@/components/automation/AutomationRunStepList";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Dialog, DialogBody, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { useFetchAutomationRun } from "@/hooks/AutomationRunHooks";
import { formatVersionTime } from "@/utils/TimeUtility";

interface AutomationRunDetailDialogProps {
  automationId: string;
  runId: string | null;
  onOpenChange: (open: boolean) => void;
}

export const AutomationRunDetailDialog = ({ automationId, runId, onOpenChange }: AutomationRunDetailDialogProps) => {
  const { data: run, error, isPending } = useFetchAutomationRun(automationId, runId ?? undefined);

  return (
    <Dialog open={runId != null} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle className="font-mono text-base break-all">{run?.event_topic ?? "Run"}</DialogTitle>
          <DialogDescription className="flex flex-wrap items-center gap-3 text-sm">
            {run && <AutomationRunOutcomeBadge outcome={run.outcome} />}
            {run && <span className="font-mono text-xs tabular-nums">{formatDurationMs(run.duration_ms)}</span>}
            {run && <span className="font-mono text-xs">{formatVersionTime(run.started_at)}</span>}
          </DialogDescription>
        </DialogHeader>
        <DialogBody className="space-y-4">
          {isPending && <LoadingDisplay />}
          {error && <ErrorDisplay error={error} />}
          {run && (
            <div className="space-y-4">
              {run.error && (
                <p className="rounded-r-md border-l-2 border-destructive bg-destructive/5 px-3 py-2 font-mono text-xs whitespace-pre-wrap break-words">{run.error}</p>
              )}
              {run.steps && run.steps.length > 0 && <AutomationRunStepList runId={run.id} steps={run.steps} />}
              <AutomationRunLogView logs={run.logs} />
            </div>
          )}
        </DialogBody>
      </DialogContent>
    </Dialog>
  );
};
