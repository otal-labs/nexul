import { DatabaseBackup, Play, Trash2 } from "lucide-react";
import { useState } from "react";

import { backupConfigured, backupHeadline, type BackupSettings, BackupStatus } from "@nexul/client-core/backups";

import { ActionButton } from "@/components/action/ActionButton";
import { BackupBucketRow, BackupKeepRow, BackupNightlyRow } from "@/components/backups/BackupFields";
import { BackupProposalPanel } from "@/components/backups/BackupProposalPanel";
import { BackupsFeed } from "@/components/backups/BackupsFeed";
import { RestoreNotice } from "@/components/backups/RestoreNotice";
import { useBackupScheduleForm } from "@/components/backups/useBackupScheduleForm";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ConfirmDestroyButton } from "@/components/settings/ConfirmDestroyButton";
import { GatedSaveBar } from "@/components/settings/GatedSaveBar";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsRows } from "@/components/settings/SettingsRow";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { useBackups, useBackupSettings, useRemoveBackupSettings, useRunBackup } from "@/hooks/BackupHooks";
import { proposalShown } from "@/models/Backup";
import { formatRelativeTime } from "@/utils/TimeUtility";

const FORM_ID = "backups-form";
const TITLE = "Backups";
const DESCRIPTION = "Copy the instance database to a bucket you own every night, and restore the instance from a copy.";

// On or off from the settings, and how the newest backup went from the list, once it has loaded.
const BackupsStatus = ({ settings }: { settings: BackupSettings }) => {
  const newest = useBackups().data?.items[0];
  const headline = backupHeadline(settings.enabled, newest);
  const detail = newest ? `last ${formatRelativeTime(newest.started_at)}` : "no backup yet";
  return (
    <>
      {headline === "failed" && (
        <SettingsStatus tone="destructive" detail={detail}>
          Last backup failed
        </SettingsStatus>
      )}
      {headline !== "failed" && (
        <SettingsStatus tone={headline === "on" ? "success" : "muted"} detail={detail}>
          {headline === "on" ? "On" : "Off"}
        </SettingsStatus>
      )}
    </>
  );
};

const RemoveButton = () => {
  const remove = useRemoveBackupSettings();
  return (
    <ConfirmDestroyButton
      icon={Trash2}
      idleLabel="Remove settings"
      confirmLabel="Remove"
      labelled
      loading={remove.isPending}
      onConfirm={() => remove.mutate()}
      gate={{ permission: "instance:write", verb: "remove the backup settings" }}
    />
  );
};

const BackupNowButton = () => {
  const run = useRunBackup();
  const running = useBackups().data?.items.some((b) => b.status === BackupStatus.Running) ?? false;
  return (
    <ActionButton permission="instance:write" verb="take a backup" type="button" variant="outline" size="sm" icon={Play} loading={run.isPending || running} onClick={() => run.mutate()}>
      Back up now
    </ActionButton>
  );
};

const BackupsBody = ({ settings }: { settings: BackupSettings }) => {
  const { form, disabled, saved, onSubmit } = useBackupScheduleForm(settings);
  const configured = backupConfigured(settings);
  const [read, setRead] = useState(() => proposalShown(settings.proposal));
  return (
    <SettingsCard
      id="backups"
      title={TITLE}
      description={DESCRIPTION}
      icon={DatabaseBackup}
      aside={<BackupsStatus settings={settings} />}
      footer={
        <>
          {configured && <RemoveButton />}
          {configured && <BackupNowButton />}
          <GatedSaveBar
            permission="instance:write"
            verb="change the backup settings"
            form={FORM_ID}
            dirty={form.formState.isDirty}
            saving={form.formState.isSubmitting}
            saved={saved}
            onDiscard={() => form.reset()}
          />
        </>
      }
    >
      {settings.restore && <RestoreNotice restore={settings.restore} />}
      {settings.proposal && <BackupProposalPanel settings={settings} proposal={settings.proposal} read={read} onRead={setRead} />}
      <form id={FORM_ID} onSubmit={onSubmit}>
        <SettingsRows>
          <BackupBucketRow settings={settings} />
          <BackupKeepRow control={form.control} disabled={disabled} />
          <BackupNightlyRow control={form.control} disabled={disabled || !configured} settings={settings} />
        </SettingsRows>
      </form>
      {configured && <BackupsFeed />}
    </SettingsCard>
  );
};

export const BackupsSection = () => {
  const { data, isPending, error } = useBackupSettings();
  return (
    <>
      {isPending && (
        <SettingsCard id="backups" title={TITLE} icon={DatabaseBackup}>
          <LoadingDisplay />
        </SettingsCard>
      )}
      {error && (
        <SettingsCard id="backups" title={TITLE} icon={DatabaseBackup}>
          <ErrorDisplay error={error} />
        </SettingsCard>
      )}
      {data && <BackupsBody settings={data} />}
    </>
  );
};
