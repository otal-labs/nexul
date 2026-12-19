import { Controller, type Control } from "react-hook-form";

import { backupConfigured } from "@nexul/client-core/backups";

import { BackupBucketDialog } from "@/components/backups/BackupBucketDialog";
import { FormInput } from "@/components/FormInput";
import { SettingsRow } from "@/components/settings/SettingsRow";
import { Switch } from "@/components/ui/switch";
import { BackupMaxKeep, type BackupScheduleFormData, type BackupSettings } from "@/models/Backup";
import { formatAheadTime } from "@/utils/TimeUtility";

type FieldProps = { control: Control<BackupScheduleFormData>; disabled: boolean };

const bucketPath = (s: BackupSettings) => (s.prefix === "" ? s.bucket : `${s.bucket}/${s.prefix}`);

// Where the copies go: the saved bucket as an identifier with its endpoint under it, and the dialog that changes it.
export const BackupBucketRow = ({ settings }: { settings: BackupSettings }) => {
  const configured = backupConfigured(settings);
  return (
    <SettingsRow label="Bucket" description="S3-compatible storage you own. Its key is checked for listing, uploading, downloading and deleting before it is saved.">
      <div className="flex w-full flex-wrap items-center justify-end gap-x-3 gap-y-2">
        {configured && (
          <span className="min-w-0 text-right">
            <span className="block font-mono text-xs break-all">{bucketPath(settings)}</span>
            <span className="block text-xs break-all text-muted-foreground">{settings.endpoint}</span>
          </span>
        )}
        <BackupBucketDialog saved={settings} />
      </div>
    </SettingsRow>
  );
};

export const BackupKeepRow = ({ control, disabled }: FieldProps) => (
  <SettingsRow
    label="Keep"
    description={`How many backups stay in the bucket, from 1 to ${BackupMaxKeep}. After each completed backup the oldest past this are deleted.`}
    htmlFor="backups-keep"
  >
    <div className="w-full">
      <FormInput control={control} name="keep" id="backups-keep" label="Keep" hideLabel inputMode="numeric" disabled={disabled} />
    </div>
  </SettingsRow>
);

const nightlyHint = (s: BackupSettings) => {
  if (!backupConfigured(s)) return "Set up a bucket first.";
  if (s.enabled && s.next_run_at) return `At 02:00 UTC. Next: ${formatAheadTime(s.next_run_at)}.`;
  return "At 02:00 UTC. The first one runs within the hour.";
};

export const BackupNightlyRow = ({ control, disabled, settings }: FieldProps & { settings: BackupSettings }) => (
  <SettingsRow label="Back up every night" description={nightlyHint(settings)} htmlFor="backups-nightly">
    <Controller
      control={control}
      name="enabled"
      render={({ field }) => <Switch id="backups-nightly" checked={field.value} onCheckedChange={field.onChange} disabled={disabled} />}
    />
  </SettingsRow>
);
