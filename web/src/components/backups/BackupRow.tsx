import { type Backup, BackupStatus } from "@nexul/client-core/backups";
import { formatBytes } from "@nexul/client-core/fileSize";

import { RestoreBackupDialog } from "@/components/backups/RestoreBackupDialog";
import { SettingsStatus, type SettingsStatusTone } from "@/components/settings/SettingsStatus";
import { formatAheadTime } from "@/utils/TimeUtility";

interface State {
  tone: SettingsStatusTone;
  label: string;
  detail: string;
}

const madeBy = { manual: "taken by hand", schedule: "nightly", found: "from before the restore" } as const;

// A found copy was never opened by this instance, so it says so rather than claim the check.
const stateOf = (b: Backup): State => {
  if (b.status === BackupStatus.Running) return { tone: "warning", label: "Running", detail: "copying the database and uploading it" };
  if (b.status === BackupStatus.Failed) return { tone: "destructive", label: "Failed", detail: b.error ?? "" };
  if (b.verified_at) return { tone: "success", label: "Checked", detail: madeBy[b.origin] };
  return { tone: "muted", label: "Found", detail: "in the bucket, checked when it is restored" };
};

// One backup: when it was taken over its name, its state on the second line, its size and the restore at the end.
export const BackupRow = ({ backup }: { backup: Backup }) => {
  const state = stateOf(backup);
  return (
    <li className="flex min-h-14 items-center gap-3 py-2.5">
      <div className="min-w-0 flex-1 space-y-0.5">
        <p className="flex flex-wrap items-baseline gap-x-3 text-row">
          <span>{formatAheadTime(backup.started_at)}</span>
          <span className="font-mono text-xs break-all text-muted-foreground">{backup.name}</span>
        </p>
        <SettingsStatus tone={state.tone} detail={state.detail} className="text-xs">
          {state.label}
        </SettingsStatus>
      </div>
      {backup.size_bytes > 0 && <span className="shrink-0 font-mono text-xs text-muted-foreground tabular-nums">{formatBytes(backup.size_bytes)}</span>}
      {backup.status === BackupStatus.Completed && <RestoreBackupDialog backup={backup} />}
    </li>
  );
};
