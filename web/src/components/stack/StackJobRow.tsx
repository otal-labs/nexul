import { describeSchedule, zoneName } from "@nexul/client-core/autoPlayText";

import { ActionSwitch } from "@/components/action/ActionSwitch";
import { RowActionsMenu } from "@/components/settings/RowActionsMenu";
import { ColorDot, SettingsListRow } from "@/components/settings/SettingsListRow";
import { statusDotFor, type SettingsStatusTone } from "@/components/settings/SettingsStatus";
import { useUpdateStackJob } from "@/hooks/StackJobHooks";
import { useStackActions } from "@/hooks/useStackActions";
import { useStackJobActions } from "@/hooks/useStackJobActions";
import { cn } from "@/lib/utils";
import type { Stack } from "@/models/Stack";
import { jobCommandTitle, jobTitle, type JobRunStatus, type StackJob } from "@/models/StackJob";
import { inSentence } from "@/models/Schedule";
import { formatAheadTime } from "@/utils/TimeUtility";

const runTone: Record<JobRunStatus, SettingsStatusTone> = { running: "info", succeeded: "success", failed: "destructive" };

interface StackJobRowProps {
  stack: Stack;
  job: StackJob;
  services: string[];
}

// The dot is the last run's outcome; the row says when it runs, in which service, and when next.
export const StackJobRow = ({ stack, job, services }: StackJobRowProps) => {
  const answer = useStackActions(stack);
  const update = useUpdateStackJob(stack.id);
  const actions = useStackJobActions(stack, job, services);
  const words = describeSchedule(job.cron, job.timezone);
  // A schedule with no plain words shows its fields, which say more than that it is custom.
  const custom = words.startsWith("A custom schedule");
  const title = jobTitle(job);
  return (
    <SettingsListRow
      lead={<ColorDot className={statusDotFor(job.last_run ? runTone[job.last_run.status] : "muted", !job.enabled)} />}
      name={
        <span className={cn("truncate", jobCommandTitle(job) && "font-mono")} title={job.command || title}>
          {title}
        </span>
      }
      meta={
        <span title={`${job.cron} ${job.timezone}`}>
          <span className="font-mono">{job.service}</span>
          {" · "}
          {custom && <span className="font-mono">{job.cron}</span>}
          {custom ? `, ${zoneName(job.timezone)}` : words}
        </span>
      }
      count={job.enabled && job.next_run_at ? `next ${inSentence(formatAheadTime(job.next_run_at))}` : "Off"}
      actions={<RowActionsMenu subject={title} actions={actions} projectId={stack.project_id || undefined} />}
      control={
        <ActionSwitch
          permission={["stacks:write", "deploys:write"]}
          projectId={stack.project_id || undefined}
          answer={answer("stacks:write", "deploys:write")}
          verb="change this stack's jobs"
          size="sm"
          aria-label={`Run ${title}`}
          checked={job.enabled}
          disabled={update.isPending}
          onCheckedChange={(enabled) => update.mutate({ id: job.id, patch: { enabled } })}
        />
      }
    />
  );
};
