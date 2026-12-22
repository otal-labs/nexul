import { useState } from "react";

import { EmptyRow } from "@/components/EmptyRow";
import { EnterList } from "@/components/EnterList";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { JobRunDialog } from "@/components/stack/JobRunDialog";
import { JobRunRow } from "@/components/stack/JobRunRow";
import { StackJobsCard } from "@/components/stack/StackJobsCard";
import { Button } from "@/components/ui/button";
import { JOB_RUN_PAGE, useFetchStackJobRuns } from "@/hooks/StackJobHooks";
import type { Stack } from "@/models/Stack";

interface StackJobsSectionProps {
  stack: Stack;
  services: string[];
}

// The Jobs tab: what runs and when, then every run of the last 30 days, a removed job's included.
export const StackJobsSection = ({ stack, services }: StackJobsSectionProps) => {
  const { data, isPending, error, hasNextPage, fetchNextPage, isFetchingNextPage } = useFetchStackJobRuns(stack.id);
  const [openRun, setOpenRun] = useState<string | null>(null);
  const runs = data?.pages.flatMap((page) => page.items) ?? [];
  const older = (data?.pages.at(-1)?.total ?? 0) - runs.length;
  return (
    <div className="space-y-6">
      <StackJobsCard stack={stack} services={services} />
      <SettingsCard id="job-runs" title="Runs">
        {isPending && <LoadingDisplay label="Loading runs" />}
        {error && <ErrorDisplay error={error} />}
        {data && runs.length === 0 && <EmptyRow flush>No runs yet. Each one shows here for 30 days.</EmptyRow>}
        {runs.length > 0 && (
          <EnterList className="-mx-2 divide-y divide-border">
            {runs.map((run) => (
              <JobRunRow key={run.id} run={run} onSelect={setOpenRun} />
            ))}
          </EnterList>
        )}
        {hasNextPage && (
          <Button type="button" variant="ghost" size="sm" className="mt-2 -ml-2 text-muted-foreground" disabled={isFetchingNextPage} onClick={() => void fetchNextPage()}>
            {`Show ${Math.min(older, JOB_RUN_PAGE)} older`}
          </Button>
        )}
      </SettingsCard>
      <JobRunDialog stackId={stack.id} runId={openRun} onOpenChange={(open) => !open && setOpenRun(null)} />
    </div>
  );
};
