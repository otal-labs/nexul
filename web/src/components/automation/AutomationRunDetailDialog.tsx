import { runStart } from "@nexul/client-core/automationRun";
import { formatDurationMs } from "@nexul/client-core/duration";

import { AutomationRunDetail } from "@/components/automation/AutomationRunDetail";
import { AutomationRunOutcomeBadge } from "@/components/automation/AutomationRunOutcomeBadge";
import { AutomationRunStarter } from "@/components/automation/AutomationRunStarter";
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
          <DialogTitle className="font-mono text-base break-all">{run ? runStart(run) : "Run"}</DialogTitle>
          <DialogDescription className="flex flex-wrap items-center gap-3 text-sm">
            {run && <AutomationRunOutcomeBadge outcome={run.outcome} />}
            {run && <span className="font-mono text-xs tabular-nums">{formatDurationMs(run.duration_ms)}</span>}
            {run && <span className="font-mono text-xs">{formatVersionTime(run.started_at)}</span>}
          </DialogDescription>
        </DialogHeader>
        <DialogBody className="space-y-4">
          {isPending && <LoadingDisplay />}
          {error && <ErrorDisplay error={error} />}
          {run?.started_by && <AutomationRunStarter startedBy={run.started_by} inputs={run.inputs} />}
          {run && <AutomationRunDetail run={run} />}
        </DialogBody>
      </DialogContent>
    </Dialog>
  );
};
