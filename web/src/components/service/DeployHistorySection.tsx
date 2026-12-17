import { DEPLOY_PAGE_SIZE } from "@nexul/client-core/deployPages";

import { Button } from "@/components/ui/button";
import { EmptyRow } from "@/components/EmptyRow";
import { EnterList } from "@/components/EnterList";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { DeployRow } from "@/components/service/DeployRow";
import { useDeployFilter } from "@/hooks/useDeployFilter";
import { useInvestigatePlay } from "@/hooks/PlayHooks";
import { useFetchStack, useFetchStackDeployHistory } from "@/hooks/StackHooks";
import type { Deploy } from "@/models/Stack";

interface DeployHistorySectionProps {
  stackId: string;
  lastHealthy: Deploy | undefined;
}

// The Deploys tab names the list, so the card carries no title; its All / Failed sits on the tab row (DeployFilterToggle).
// Each DeployRow draws its own status, so a live update never triggers a full-row re-entrance.
export const DeployHistorySection = ({ stackId, lastHealthy }: DeployHistorySectionProps) => {
  const [show] = useDeployFilter();
  const failedOnly = show === "failed";
  const { data, isPending, error, hasNextPage, fetchNextPage, isFetchingNextPage } = useFetchStackDeployHistory(stackId, failedOnly);
  const shown = data?.pages.flatMap((p) => p.items) ?? [];
  const older = (data?.pages.at(-1)?.total ?? 0) - shown.length;
  // Shares the stack page's stack query; Diagnose shows only to someone who may run the play on its project.
  const { data: stack } = useFetchStack(stackId);
  const play = useInvestigatePlay(stack?.project_id ?? "");
  const diagnose = play && stack && shown.some((d) => d.status === "failed") ? { play, projectId: stack.project_id } : undefined;
  return (
    <section id="deploy-history" aria-label="Deploys" className="rounded-lg border border-border bg-card px-6 py-3 shadow-card">
      {isPending && <LoadingDisplay label="Loading deploys" />}
      {error && <ErrorDisplay error={error} />}
      {data && shown.length === 0 && !failedOnly && <EmptyRow flush>No deploys yet. Deploy the stack and each run shows here.</EmptyRow>}
      {data && shown.length === 0 && failedOnly && <EmptyRow flush>No failed deploys.</EmptyRow>}
      {shown.length > 0 && (
        // Pulled out by the rows' own padding, so a row's hover and focus fill exactly the space between its hairlines.
        <EnterList className="-mx-2 divide-y divide-border">
          {shown.map((deploy) => (
            <DeployRow key={deploy.id} deploy={deploy} current={deploy.id === lastHealthy?.id} diagnose={diagnose} />
          ))}
        </EnterList>
      )}
      {hasNextPage && (
        <Button type="button" variant="ghost" size="sm" className="mt-2 -ml-2 text-muted-foreground" disabled={isFetchingNextPage} onClick={() => void fetchNextPage()}>
          {`Show ${Math.min(older, DEPLOY_PAGE_SIZE)} older`}
        </Button>
      )}
    </section>
  );
};
