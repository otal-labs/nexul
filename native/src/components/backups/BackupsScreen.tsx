import { Stack, useLocalSearchParams } from "expo-router";
import { ScrollView, View } from "react-native";

import { backupConfigured, backupHeadline, type BackupHeadline, BackupStatus, type Backup, type BackupSettings, type RestoreState } from "@nexul/client-core/backups";
import { formatMemory } from "@nexul/client-core/stackStats";

import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { FactRow } from "@/components/FactRow";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ScreenHeader } from "@/components/ScreenHeader";
import { SettingsCard } from "@/components/SettingsCard";
import { Text } from "@/components/ui/text";
import { useFetchBackupSettings, useFetchNewestBackup } from "@/hooks/BackupHooks";
import { useNotification } from "@/hooks/NotificationHooks";
import { formatSendTime } from "@/lib/time";
import { cn } from "@/lib/utils";

const HEADLINE: Record<BackupHeadline, { label: string; dot: string }> = {
  failed: { label: "Last backup failed", dot: "bg-destructive" },
  on: { label: "On, every night", dot: "bg-success" },
  off: { label: "Off", dot: "bg-muted-foreground" },
};

const STATUS: Record<BackupStatus, { label: string; dot: string }> = {
  [BackupStatus.Running]: { label: "Running", dot: "bg-info" },
  [BackupStatus.Completed]: { label: "Completed", dot: "bg-success" },
  [BackupStatus.Failed]: { label: "Failed", dot: "bg-destructive" },
};

const Dot = ({ className }: { className: string }) => <View className={cn("size-2.5 rounded-full", className)} />;

// Where a restore stands since the server started, in the web card's words.
const restoreLine = (restore: RestoreState): string => {
  if (restore.state === "preparing") return `Restoring from ${restore.name}: the copy is being downloaded and checked. Nothing has changed yet.`;
  if (restore.state === "failed") return [`The restore from ${restore.name} was refused.`, restore.error, "Nothing was changed."].filter(Boolean).join(" ");
  if (restore.kept_as) return `Restored from ${restore.name}. The database from before the restore is kept on the server as data/backups/${restore.kept_as}.`;
  return `Restored from ${restore.name}. The instance now holds that copy.`;
};

const Newest = ({ backup }: { backup: Backup }) => (
  <SettingsCard title="Newest backup">
    <FactRow first label="Status">
      <Dot className={STATUS[backup.status].dot} />
      <Text className="text-row">{STATUS[backup.status].label}</Text>
    </FactRow>
    <FactRow label="Started">
      <Text className="text-right text-row">{formatSendTime(backup.started_at)}</Text>
    </FactRow>
    {backup.status === BackupStatus.Completed && (
      <FactRow label="Size">
        <Text className="font-mono text-row">{formatMemory(backup.size_bytes)}</Text>
      </FactRow>
    )}
    <FactRow label="Name">
      <Text numberOfLines={1} className="min-w-0 shrink font-mono text-xs text-muted-foreground">
        {backup.name}
      </Text>
    </FactRow>
    {backup.status === BackupStatus.Failed && backup.error && <Text className="border-t border-border px-4 py-3 text-row text-destructive">{backup.error}</Text>}
  </SettingsCard>
);

const Status = ({ settings }: { settings: BackupSettings }) => {
  const newest = useFetchNewestBackup();
  const backup = newest.data?.items[0];
  const headline = HEADLINE[backupHeadline(settings.enabled, backup)];
  return (
    <View className="gap-6">
      {newest.data && (
        <View className="flex-row items-center gap-2 px-1">
          <Dot className={headline.dot} />
          <Text className="min-w-0 flex-1 text-body font-medium">{headline.label}</Text>
        </View>
      )}
      {settings.restore && <Text className="rounded-xl border border-border bg-card px-4 py-3 text-row">{restoreLine(settings.restore)}</Text>}
      <SettingsCard title="Schedule">
        <FactRow first label="Bucket">
          <Text numberOfLines={1} className="min-w-0 shrink font-mono text-xs">
            {settings.bucket}
          </Text>
        </FactRow>
        <FactRow label="Keeps">
          <Text className="text-row">{`${settings.keep} newest`}</Text>
        </FactRow>
        {settings.enabled && settings.next_run_at && (
          <FactRow label="Next">
            <Text className="text-right text-row">{formatSendTime(settings.next_run_at)}</Text>
          </FactRow>
        )}
      </SettingsCard>
      {newest.isPending && <LoadingDisplay message="Loading the newest backup" />}
      {newest.error && <ErrorDisplay error={newest.error} className="px-0" />}
      {newest.data && !backup && <EmptyRow message="No backup yet. The first runs tonight, or from Back up now on the web." />}
      {backup && <Newest backup={backup} />}
    </View>
  );
};

// The instance's backups, read-only: whether they run, how the newest went and any restore. Changing them stays on the web.
export const BackupsScreen = () => {
  // A backup notice opens here with its title, as the web's detail panel shows it; a link names only the id, so the text is always the server's.
  const { notice: noticeId } = useLocalSearchParams<{ notice?: string }>();
  const notice = useNotification(noticeId).data?.subject_title;
  const { data: settings, error, isPending } = useFetchBackupSettings();
  return (
    <ScrollView className="flex-1 bg-background" contentContainerClassName="pb-8">
      <Stack.Screen options={{ title: "Backups" }} />
      <ScreenHeader eyebrow="Instance" title="Backups" meta="A copy of the instance database in a bucket you own" className="pt-2" />
      <View className="gap-6 px-4">
        {notice && <Text className="rounded-xl border border-border bg-card px-4 py-3 text-body font-medium">{notice}</Text>}
        {isPending && <LoadingDisplay message="Loading backups" />}
        {error && <ErrorDisplay error={error} notFound="You can't see this instance's backups." className="px-0" />}
        {settings?.proposal && (
          <Text className="rounded-xl border border-border bg-card px-4 py-3 text-row">
            A change to these settings is proposed. Read and approve it on the web, under Settings, Instance.
          </Text>
        )}
        {settings && !backupConfigured(settings) && <EmptyRow message="No bucket saved, so nothing is backed up. Set one up on the web, under Settings, Instance." />}
        {settings && backupConfigured(settings) && <Status settings={settings} />}
        {settings && <Text className="px-1 text-row text-muted-foreground">Changing the schedule, backing up now and restoring stay on the web.</Text>}
      </View>
    </ScrollView>
  );
};
