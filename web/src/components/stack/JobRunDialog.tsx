import { ErrorDisplay } from "@/components/ErrorDisplay";
import { EmptyRow } from "@/components/EmptyRow";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { JobRunStatusBadge } from "@/components/stack/JobRunStatusBadge";
import { Dialog, DialogBody, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { useFetchStackJobRun } from "@/hooks/StackJobHooks";
import { storedJobName, type JobRun } from "@/models/StackJob";
import { formatStepDuration } from "@/utils/DeployLogUtility";
import { formatVersionTime } from "@/utils/TimeUtility";

interface JobRunDialogProps {
  stackId: string;
  runId: string | null;
  onOpenChange: (open: boolean) => void;
}

const noOutput = (run: JobRun): string => {
  if (run.output_withheld) return "You need the right to read this stack's logs to see the output.";
  if (run.status === "running") return "The output shows once the run ends.";
  return "No output kept";
};

export const JobRunDialog = ({ stackId, runId, onOpenChange }: JobRunDialogProps) => {
  const { data: run, error, isPending } = useFetchStackJobRun(stackId, runId);
  return (
    <Dialog open={runId != null} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle className="text-base break-words">{run ? storedJobName(run.job_name, run.service) : "Run"}</DialogTitle>
          <DialogDescription className="flex flex-wrap items-center gap-3 text-sm">
            {run && <JobRunStatusBadge status={run.status} />}
            {run?.exit_code !== undefined && <span className="font-mono text-xs tabular-nums">{`exit ${run.exit_code}`}</span>}
            {run && run.duration_ms > 0 && <span className="font-mono text-xs tabular-nums">{formatStepDuration(run.duration_ms)}</span>}
            {run && <span className="font-mono text-xs">{formatVersionTime(run.started_at)}</span>}
            {run && <span className="font-mono text-xs">{run.service}</span>}
          </DialogDescription>
        </DialogHeader>
        <DialogBody className="space-y-4">
          {isPending && <LoadingDisplay />}
          {error && <ErrorDisplay error={error} />}
          {run?.error && (
            <p className="rounded-r-md border-l-2 border-destructive bg-destructive/5 px-3 py-2 font-mono text-xs whitespace-pre-wrap break-words">{run.error}</p>
          )}
          {run && (
            <div className="terminal-window">
              <div className="terminal-window__bar">
                <span className="terminal-window__dot" aria-hidden />
                <span className="terminal-window__dot" aria-hidden />
                <span className="terminal-window__dot" aria-hidden />
                <span className="terminal-window__title">Output</span>
              </div>
              <div className="terminal-window__body">
                {!run.output && <EmptyRow>{noOutput(run)}</EmptyRow>}
                {run.output && <pre className="whitespace-pre-wrap break-words">{run.output}</pre>}
              </div>
            </div>
          )}
        </DialogBody>
      </DialogContent>
    </Dialog>
  );
};
