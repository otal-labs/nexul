import { ArrowRight, ArrowUpRight, RefreshCw } from "lucide-react";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Fact } from "@/components/Fact";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { InstanceUpgradeProgress } from "@/components/settings/InstanceUpgradeProgress";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsHint } from "@/components/settings/SettingsHint";
import { SettingsStatus, type SettingsStatusTone } from "@/components/settings/SettingsStatus";
import { ActionButton } from "@/components/action/ActionButton";
import { Button } from "@/components/ui/button";
import {
  useInstanceUpgrade,
  useRefreshInstanceUpgrade,
  useRequestInstanceUpgrade,
} from "@/hooks/InstanceUpgradeHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { formatRelativeTime } from "@/utils/TimeUtility";
import { isUpgradeInProgress, UpgradeRecordStatus, type InstanceUpgrade, type InstanceUpgradeRecord, type OldRunMasking } from "@/models/InstanceUpgrade";

// "dev build" gets a friendlier line than the raw reason string; every other reason already reads as one.
const reasonCopy = (reason: string): string =>
  reason === "dev build" ? "This build can't upgrade itself." : `Can't upgrade yet: ${reason}.`;

const NEWEST_RELEASE_REASON = "already on the newest release";

// The instance never moved, so the failure is still the story and the next click is a retry.
const isUnresolvedFailure = (data: InstanceUpgrade): boolean =>
  data.upgrade?.status === UpgradeRecordStatus.Failed && data.upgrade.to_version !== data.version;

const statusOf = (data: InstanceUpgrade): { headline: string; tone: SettingsStatusTone } => {
  if (data.upgrade && isUpgradeInProgress(data.upgrade)) {
    return { headline: "Upgrading", tone: "info" };
  }
  if (data.upgrade && isUnresolvedFailure(data)) {
    return { headline: `Upgrade to ${data.upgrade.to_version} failed`, tone: "destructive" };
  }
  if (!data.latest) return { headline: "No release to compare against", tone: "muted" };
  if (data.update_available) return { headline: `${data.latest.version} is available`, tone: "info" };
  return { headline: "Up to date", tone: "success" };
};

const InstanceVersionStatus = () => {
  const { data } = useInstanceUpgrade();
  if (!data) return null;
  const { headline, tone } = statusOf(data);
  return <SettingsStatus tone={tone}>{headline}</SettingsStatus>;
};

const ReleaseLink = ({ release }: { release: NonNullable<InstanceUpgrade["latest"]> }) => (
  <a
    href={release.url}
    target="_blank"
    rel="noreferrer"
    aria-label={`Release notes for ${release.version}`}
    className="inline-flex min-w-0 items-center gap-1 font-mono underline-offset-2 hover:underline"
  >
    <span className="break-all">{release.version}</span>
    <ArrowUpRight className="size-3.5 shrink-0 text-muted-foreground" aria-hidden />
  </a>
);

// While an upgrade runs, the two versions it moves between stand in for the facts.
const VersionJump = ({ record, latest }: { record: InstanceUpgradeRecord; latest: InstanceUpgrade["latest"] }) => (
  <p className="flex flex-wrap items-center gap-x-3 gap-y-1 text-base font-medium">
    <span className="font-mono break-all text-muted-foreground">{record.from_version}</span>
    <ArrowRight className="size-4 shrink-0 text-muted-foreground" aria-hidden />
    <span className="sr-only">to</span>
    {latest?.version === record.to_version && <ReleaseLink release={latest} />}
    {latest?.version !== record.to_version && <span className="font-mono break-all">{record.to_version}</span>}
  </p>
);

const InstanceVersionFacts = ({ data }: { data: InstanceUpgrade }) => {
  return (
    <dl className="grid grid-cols-3 gap-x-6 gap-y-4">
      <Fact plain label="Running">
        <span className="font-mono break-all">{data.version}</span>
      </Fact>
      <Fact plain label="Channel">{data.channel}</Fact>
      <Fact plain label="Newest">
        {!data.latest && <span className="text-muted-foreground">None</span>}
        {data.latest && <ReleaseLink release={data.latest} />}
      </Fact>
    </dl>
  );
};

const maskingLine = ({ done, rows_checked, rows_changed, secrets_masked, rows_skipped, finished_at }: OldRunMasking): string => {
  const checked = `${rows_checked.toLocaleString()} old ${rows_checked === 1 ? "run or message" : "runs and messages"}`;
  if (!done) return `Hiding secrets in old runs · ${checked} checked so far`;
  const found = secrets_masked === 0 ? "No secrets found in any" : `${secrets_masked.toLocaleString()} ${secrets_masked === 1 ? "secret" : "secrets"} hidden in ${rows_changed.toLocaleString()}`;
  const left = rows_skipped > 0 ? ` · ${rows_skipped.toLocaleString()} left as they were` : "";
  return `${found} of ${checked}${left} · ${formatRelativeTime(finished_at ?? "")}`;
};

const InstanceVersionBody = ({ data }: { data: InstanceUpgrade }) => {
  const record = data.upgrade;
  const inProgress = isUpgradeInProgress(record);
  const showReason =
    !data.can_upgrade && !inProgress && data.reason !== "" && data.reason !== NEWEST_RELEASE_REASON;

  return (
    <div className="@container space-y-6">
      {record && inProgress && <VersionJump record={record} latest={data.latest} />}
      {!inProgress && <InstanceVersionFacts data={data} />}
      {showReason && <SettingsHint>{reasonCopy(data.reason)}</SettingsHint>}
      {record && (inProgress || isUnresolvedFailure(data)) && <InstanceUpgradeProgress record={record} />}
      {record && record.status === UpgradeRecordStatus.Completed && (
        <p className="text-xs text-muted-foreground">
          Upgraded from <span className="font-mono">{record.from_version}</span> ·{" "}
          {formatRelativeTime(record.updated_at)}
        </p>
      )}
      {data.old_run_masking && <p className="text-xs text-muted-foreground tabular-nums">{maskingLine(data.old_run_masking)}</p>}
    </div>
  );
};

const CheckAgainButton = () => {
  const refresh = useRefreshInstanceUpgrade();

  return (
    <Button variant="ghost" size="sm" className="-my-1.5 -mr-2.5" loading={refresh.isPending} onClick={() => refresh.mutate()}>
      <RefreshCw className="size-3.5" aria-hidden />
      Check again
    </Button>
  );
};

const upgradeLabel = (latest: InstanceUpgrade["latest"], retry: boolean): string => {
  if (retry) return "Try again";
  if (latest) return `Upgrade to ${latest.version}`;
  return "Upgrade";
};

const UpgradeButton = ({ latest, retry }: { latest: InstanceUpgrade["latest"]; retry: boolean }) => {
  const requestUpgrade = useRequestInstanceUpgrade();
  const { open: confirm } = useConfirmationDialog();

  const onUpgradeClick = async () => {
    const ok = await confirm({
      title: latest ? `Upgrade to ${latest.version}?` : "Upgrade this instance?",
      message: "Nexul downloads the release and restarts its services. The app reconnects when it's back.",
      confirmLabel: "Upgrade",
      destructive: false,
    });
    if (ok) requestUpgrade.mutate();
  };

  return (
    <ActionButton permission="instance:write" verb="upgrade the instance" size="sm" onClick={() => void onUpgradeClick()} loading={requestUpgrade.isPending}>
      {upgradeLabel(latest, retry)}
    </ActionButton>
  );
};

// The check sits beside the state it refreshes, so the footer strip is only there when there is an upgrade to start.
const InstanceVersionAside = () => {
  const { data } = useInstanceUpgrade();
  return (
    <>
      <InstanceVersionStatus />
      {data && !isUpgradeInProgress(data.upgrade) && <CheckAgainButton />}
    </>
  );
};

export const InstanceVersionSection = () => {
  const { data, isPending, error } = useInstanceUpgrade();

  return (
    <SettingsCard
      id="instance-version"
      title="Instance version"
      aside={<InstanceVersionAside />}
      footer={data && !isUpgradeInProgress(data.upgrade) && data.can_upgrade && <UpgradeButton latest={data.latest} retry={isUnresolvedFailure(data)} />}
    >
      {isPending && <LoadingDisplay />}
      {error && !isUpgradeInProgress(data?.upgrade ?? null) && <ErrorDisplay error={error} />}
      {data && <InstanceVersionBody data={data} />}
    </SettingsCard>
  );
};
