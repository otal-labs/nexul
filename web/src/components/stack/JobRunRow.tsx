import { ChevronRight } from "lucide-react";

import { elapsedShort } from "@nexul/client-core/duration";

import { JobRunStatusBadge } from "@/components/stack/JobRunStatusBadge";
import { useNow } from "@/hooks/useNow";
import { cn } from "@/lib/utils";
import { jobRunDetail, jobRunLabel, storedJobName, type JobRun } from "@/models/StackJob";
import { formatStepDuration } from "@/utils/DeployLogUtility";
import { formatColumnTime, formatFullTime, formatVersionTime } from "@/utils/TimeUtility";

interface JobRunRowProps {
  run: JobRun;
  onSelect: (runId: string) => void;
}

// The deploy list's columns: status, which job and why it failed, how long, when.
export const JobRunRow = ({ run, onSelect }: JobRunRowProps) => {
  const running = run.status === "running";
  const now = useNow(running);
  const detail = jobRunDetail(run);
  const name = storedJobName(run.job_name, run.service);
  return (
    <li>
      <button
        type="button"
        onClick={() => onSelect(run.id)}
        aria-label={[jobRunLabel[run.status], name, detail || run.service, formatVersionTime(run.started_at)].join(", ")}
        className="grid min-h-11 w-full grid-cols-[6.5rem_minmax(0,1fr)_4rem_7rem_1rem] items-center gap-x-4 rounded-md px-2 py-2.5 text-left text-sm transition-colors duration-150 ease-standard hover:bg-accent/60 inset-focus"
      >
        <JobRunStatusBadge status={run.status} className={cn("text-row", run.status === "succeeded" && "text-muted-foreground")} />
        <span className="flex min-w-0 items-baseline gap-2">
          <span className="max-w-3/5 shrink-0 truncate text-row" title={name}>
            {name}
          </span>
          <span className="min-w-0 truncate font-mono text-xs text-muted-foreground" title={detail || run.service}>
            {detail || run.service}
          </span>
        </span>
        <span className="text-right font-mono text-xs whitespace-nowrap text-muted-foreground tabular-nums">
          {running && elapsedShort(run.started_at, now)}
          {!running && run.duration_ms > 0 && formatStepDuration(run.duration_ms)}
        </span>
        <time dateTime={run.started_at} title={formatFullTime(run.started_at)} className="text-right font-mono text-xs whitespace-nowrap text-muted-foreground tabular-nums">
          {formatColumnTime(run.started_at)}
        </time>
        <ChevronRight aria-hidden className="size-4 text-muted-foreground" />
      </button>
    </li>
  );
};
