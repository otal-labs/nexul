import { RefreshCw, ShieldAlertIcon } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router";

import { ActionButton } from "@/components/action/ActionButton";
import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { InlineNotice } from "@/components/InlineNotice";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { PlayButton } from "@/components/play/PlayButton";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { settingsListClass } from "@/components/settings/SettingsRow";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { StackFindingRow } from "@/components/stack/StackFindingRow";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { useHasInstancePermission } from "@/hooks/AccessHooks";
import { useFixVulnerabilitiesPlay } from "@/hooks/PlayHooks";
import { FINDING_PAGE, useFetchStackScan, useScanStack } from "@/hooks/StackScanHooks";
import { useStackActions } from "@/hooks/useStackActions";
import type { Stack } from "@/models/Stack";
import { imageTitle, openWords, totalOf, type StackScan } from "@/models/StackScan";
import { formatRelativeTime, formatShortDate } from "@/utils/TimeUtility";

interface StackVulnerabilitiesSectionProps {
  stack: Stack;
}

// What stands between the list and the truth: a failed scan, an old list, an image nobody could read. Silence would read as clean.
const ScanNotices = ({ scan }: { scan: StackScan }) => (
  <>
    {scan.blocked && <InlineNotice tone="warning" title="No scan runs now">{scan.blocked}</InlineNotice>}
    {scan.waiting && <InlineNotice tone="info" title="Another stack is scanned first">{"A machine scans one stack at a time. This one starts by itself after that."}</InlineNotice>}
    {scan.error && (
      <InlineNotice title="The last scan failed">
        {scan.error}
        {scan.scanned_at && ` The list is from ${formatRelativeTime(scan.scanned_at)}.`}
      </InlineNotice>
    )}
    {scan.list_note && <InlineNotice tone="warning" title="Scanned with an older list">{scan.list_note}</InlineNotice>}
    {scan.images.some((image) => image.not_reached) && (
      <InlineNotice tone="info" title="Not every image was reached">
        {`The scan ran out of time for ${scan.images.filter((image) => image.not_reached).map(imageTitle).join(", ")}. The next one starts there.`}
      </InlineNotice>
    )}
    {scan.images.filter((image) => image.error && !image.not_reached).map((image) => (
      <InlineNotice key={`${image.ref} ${image.containers.join()}`} tone="warning" title={`${imageTitle(image)} was not scanned`}>{image.error}</InlineNotice>
    ))}
  </>
);

const ScanFacts = ({ scan }: { scan: StackScan }) => (
  <div className="space-y-0.5">
    <p className="text-sm">{openWords(scan)}</p>
    <p className="text-xs text-muted-foreground">
      {scan.scanned_at && `Scanned ${formatRelativeTime(scan.scanned_at)}`}
      {scan.list_built_at && ` against the list of ${formatShortDate(scan.list_built_at)}`}
      {!!scan.left_out && `. ${scan.left_out} more are not kept; these come first`}
    </p>
  </div>
);

export const StackVulnerabilitiesSection = ({ stack }: StackVulnerabilitiesSectionProps) => {
  const [accepted, setAccepted] = useState(false);
  const { data, isPending, error, hasNextPage, fetchNextPage, isFetchingNextPage } = useFetchStackScan(stack.id, accepted);
  const scanNow = useScanStack(stack.id);
  const fix = useFixVulnerabilitiesPlay(stack.project_id);
  const answer = useStackActions(stack);
  const mayTurnOn = useHasInstancePermission("instance:write");
  const scan = data?.pages[0];
  const findings = data?.pages.flatMap((page) => page.findings.items) ?? [];
  const more = (data?.pages.at(-1)?.findings.total ?? 0) - findings.length;
  return (
    <SettingsCard
      id="vulnerabilities"
      title="Vulnerabilities"
      icon={ShieldAlertIcon}
      description="Known vulnerabilities in the images this stack runs, looked up once a day and after each deploy. None of them stops a deploy."
      aside={
        scan?.enabled && (
          <>
            {scan.running && <SettingsStatus tone="info">Scanning</SettingsStatus>}
            {!scan.running && scan.waiting && <SettingsStatus tone="info">Waiting to scan</SettingsStatus>}
            {!scan.running && !scan.waiting && (
              <ActionButton
                permission="stacks:write"
                projectId={stack.project_id || undefined}
                answer={answer("stacks:write")}
                verb="scan this stack"
                variant="outline"
                size="sm"
                icon={RefreshCw}
                blocked={scan.blocked}
                disabled={scanNow.isPending}
                onClick={() => scanNow.mutate()}
              >
                Scan now
              </ActionButton>
            )}
            {fix && totalOf(scan.fixable) > 0 && <PlayButton play={fix} projectId={stack.project_id} targetType="stack" targetId={stack.id} label="Fix" />}
          </>
        )
      }
    >
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {scan && !scan.enabled && (
        <EmptyRow flush>
          {"Image scans are off for this instance. "}
          {mayTurnOn && <Link to="/settings/instance#image-scans" className="underline underline-offset-2">Turn them on</Link>}
          {!mayTurnOn && "Someone who manages the instance can turn them on."}
        </EmptyRow>
      )}
      {scan?.enabled && (
        <div className="space-y-4">
          <ScanNotices scan={scan} />
          {!scan.scanned_at && !scan.error && <EmptyRow flush>Not scanned yet.</EmptyRow>}
          {scan.scanned_at && (
            <div className="flex flex-wrap items-start justify-between gap-3">
              <ScanFacts scan={scan} />
              {(scan.accepted > 0 || accepted) && (
                <label className="flex items-center gap-2 text-xs text-muted-foreground">
                  {`Show accepted (${scan.accepted})`}
                  <Switch size="sm" checked={accepted} onCheckedChange={setAccepted} aria-label="Show accepted vulnerabilities" />
                </label>
              )}
            </div>
          )}
          {findings.length > 0 && (
            <ul className={settingsListClass}>
              {findings.map((finding) => <StackFindingRow key={finding.finding_id} stack={stack} finding={finding} />)}
            </ul>
          )}
          {hasNextPage && (
            <Button type="button" variant="ghost" size="sm" className="-ml-2 text-muted-foreground" disabled={isFetchingNextPage} onClick={() => void fetchNextPage()}>
              {`Show ${Math.min(more, FINDING_PAGE)} more`}
            </Button>
          )}
        </div>
      )}
    </SettingsCard>
  );
};
