import { useInstanceUpgrade } from "@/hooks/InstanceUpgradeHooks";
import { useNow } from "@/hooks/useNow";
import { cn } from "@/lib/utils";
import { isUpgradeInProgress, UpgradeRecordStatus, type InstanceUpgradeRecord } from "@/models/InstanceUpgrade";
import { type ServerStart, useServerUpdateStore } from "@/stores/serverUpdateStore";
import { formatStepDuration } from "@/utils/DeployLogUtility";

const PHASES = ["Handing off to this machine", "Downloading and installing", "Restarting"];

// A failed poll mid-upgrade is the server restarting, so it moves the bar on instead of showing an error.
const currentPhase = (record: InstanceUpgradeRecord, restarting: boolean): number => {
  if (record.status === UpgradeRecordStatus.Failed) return 1;
  if (restarting) return 2;
  return record.status === UpgradeRecordStatus.Started ? 1 : 0;
};

// Only a starting server counts its steps; its first and last have no count, nor does a download.
const countedShare = (starting: ServerStart | null): number | null => {
  if (!starting || starting.done === 0 || starting.done >= starting.total) return null;
  return (100 * starting.done) / starting.total;
};

const ActiveFill = ({ failed, share }: { failed: boolean; share: number | null }) => {
  if (failed) return <div className="h-full bg-destructive" />;
  if (share === null) return <div className="busy-bar h-full rounded-full bg-brand" />;
  return <div className="h-full rounded-full bg-brand transition-[width] duration-300 ease-standard" style={{ width: `${share}%` }} />;
};

interface UpgradeBarProps {
  phase: number;
  failed: boolean;
  share: number | null;
  label: string;
}

const UpgradeBar = ({ phase, failed, share, label }: UpgradeBarProps) => (
  <div
    role="progressbar"
    aria-label="Upgrade progress"
    aria-valuemin={0}
    aria-valuemax={PHASES.length}
    aria-valuenow={phase}
    aria-valuetext={label}
    className="grid grid-cols-[1fr_4fr_2fr] gap-1"
  >
    {PHASES.map((name, i) => (
      <div key={name} className={cn("h-1.5 overflow-hidden rounded-full bg-muted", i === phase && !failed && "bg-brand/25")}>
        {i < phase && <div className={cn("grow-in h-full", failed && "bg-destructive", !failed && "bg-brand")} />}
        {i === phase && <ActiveFill failed={failed} share={share} />}
      </div>
    ))}
  </div>
);

const UpgradeFailure = ({ error }: { error: string }) => (
  <div className="space-y-2 animate-in fade-in-0 slide-in-from-bottom-1 duration-200 ease-out">
    <div className="terminal-window min-w-0 overflow-hidden">
      <div className="terminal-window__bar">
        <span className="terminal-window__dot" aria-hidden />
        <span className="terminal-window__dot" aria-hidden />
        <span className="terminal-window__dot" aria-hidden />
        <span className="terminal-window__title">nexul upgrade</span>
      </div>
      <pre role="alert" className="terminal-window__body text-xs leading-relaxed whitespace-pre-wrap break-words">
        {error}
      </pre>
    </div>
    <p className="text-xs text-muted-foreground">
      Full output on the server: <code className="font-mono">journalctl -u &apos;nexul-upgrade-*&apos;</code>, or{" "}
      <code className="font-mono">nexul-upgrade.log</code> in Nexul&apos;s folder on a Mac or Windows PC.
    </p>
  </div>
);

export const InstanceUpgradeProgress = ({ record }: { record: InstanceUpgradeRecord }) => {
  const { error } = useInstanceUpgrade();
  const starting = useServerUpdateStore((s) => s.starting);
  const now = useNow(isUpgradeInProgress(record));
  const failed = record.status === UpgradeRecordStatus.Failed;
  const phase = currentPhase(record, Boolean(error) || starting !== null);
  const ranFor = formatStepDuration(Math.max(0, (failed ? Date.parse(record.updated_at) : now) - Date.parse(record.created_at)));
  const label = failed ? `Stopped after ${ranFor}` : (PHASES[phase] ?? "");

  return (
    <div className="space-y-4">
      <div className="space-y-2.5">
        <UpgradeBar phase={phase} failed={failed} share={countedShare(starting)} label={label} />
        <div className="flex items-baseline justify-between gap-4 text-xs">
          <p role="status" className={cn("min-w-0 font-medium", failed && "text-destructive", !failed && "shimmer-text")}>
            {label}
          </p>
          {!failed && <span className="shrink-0 font-mono text-muted-foreground tabular-nums">{ranFor}</span>}
        </div>
      </div>
      {failed && <UpgradeFailure error={record.error} />}
    </div>
  );
};
