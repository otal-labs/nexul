import { useLocalSearchParams } from "expo-router";
import { View } from "react-native";

import { backupConfigured, backupHeadline, type BackupHeadline, BackupStatus, type Backup, type BackupSettings, type RestoreState } from "@nexul/client-core/backups";
import { formatBytes } from "@nexul/client-core/fileSize";

import { Dot } from "@/components/Dot";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { FactRow } from "@/components/FactRow";
import { Row } from "@/components/Row";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenScroll } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { Well } from "@/components/Well";
import { Text } from "@/components/ui/text";
import { useFetchBackupSettings, useFetchNewestBackup } from "@/hooks/BackupHooks";
import { useNotification } from "@/hooks/NotificationHooks";
import { formatSendTime } from "@/lib/time";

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

const Note = ({ children }: { children: string }) => <Text className="overflow-hidden rounded-xl bg-card px-4 py-3 text-label">{children}</Text>;

// Where a restore stands since the server started, in the web card's words.
const restoreLine = (restore: RestoreState): string => {
  if (restore.state === "preparing") return `Restoring from ${restore.name}: the copy is being downloaded and checked. Nothing has changed yet.`;
  if (restore.state === "failed") return [`The restore from ${restore.name} was refused.`, restore.error, "Nothing was changed."].filter(Boolean).join(" ");
  if (restore.kept_as) return `Restored from ${restore.name}. The database from before the restore is kept on the server as data/backups/${restore.kept_as}.`;
  return `Restored from ${restore.name}. The instance now holds that copy.`;
};

const Newest = ({ backup }: { backup: Backup }) => (
  <Well title="Newest backup">
    <Row
      inset
      leading={<Dot className={STATUS[backup.status].dot} />}
      title={STATUS[backup.status].label}
      sub={formatSendTime(backup.started_at)}
      trailing={backup.status === BackupStatus.Completed && formatBytes(backup.size_bytes)}
    />
    {backup.status === BackupStatus.Failed && backup.error && <Text className="px-4 pb-2 pl-[37px] text-label text-destructive">{backup.error}</Text>}
    <Text selectable numberOfLines={1} className="px-4 pb-2.5 pl-[37px] font-mono text-row text-muted-foreground">
      {backup.name}
    </Text>
  </Well>
);

const Status = ({ settings }: { settings: BackupSettings }) => {
  const newest = useFetchNewestBackup();
  const backup = newest.data?.items[0];
  const headline = HEADLINE[backupHeadline(settings.enabled, backup)];
  return (
    <>
      {newest.data && (
        <Well>
          <Row
            inset
            leading={<Dot className={headline.dot} />}
            title={headline.label}
            sub={settings.enabled && settings.next_run_at ? `Next ${formatSendTime(settings.next_run_at)}` : undefined}
          />
        </Well>
      )}
      {settings.restore && <Note>{restoreLine(settings.restore)}</Note>}
      {newest.isPending && <Skeleton message="Loading the newest backup" rows={2} mark={9} sub className="px-1" />}
      {newest.error && <ErrorDisplay error={newest.error} className="px-1" />}
      {newest.data && !backup && <Text className="px-1 text-label text-muted-foreground">No backup yet. The first runs tonight, or from Back up now on the web.</Text>}
      {backup && <Newest backup={backup} />}
      <Well title="Schedule">
        <FactRow label="Bucket">
          <Text numberOfLines={1} className="min-w-0 shrink font-mono text-row">
            {settings.bucket}
          </Text>
        </FactRow>
        <FactRow label="Keeps">
          <Text className="text-label">{`${settings.keep} newest`}</Text>
        </FactRow>
      </Well>
    </>
  );
};

// The instance's backups, read-only: whether they run, how the newest went and any restore. Changing them stays on the web.
export const BackupsScreen = () => {
  // A backup notice opens here with its title, as the web's detail panel shows it; a link names only the id, so the text is always the server's.
  const { notice: noticeId } = useLocalSearchParams<{ notice?: string }>();
  const notice = useNotification(noticeId).data?.subject_title;
  const { data: settings, error, isPending } = useFetchBackupSettings();
  return (
    <Screen title="Backups">
      <ScreenScroll>
        <RecordTitle eyebrow="Instance" title="Backups" meta="A copy of the instance database in a bucket you own" />
        {isPending && <Skeleton message="Loading backups" rows={3} mark={9} sub />}
        {error && <ErrorDisplay error={error} notFound="You can't see this instance's backups." />}
        <View className="gap-3.5 px-4">
          {notice && <Text className="overflow-hidden rounded-xl bg-card px-4 py-3 text-body font-medium">{notice}</Text>}
          {settings?.proposal && <Note>A change to these settings is proposed. Read and approve it on the web, under Settings, Instance.</Note>}
          {settings && !backupConfigured(settings) && (
            <Text className="px-1 text-label text-muted-foreground">No bucket saved, so nothing is backed up. Set one up on the web, under Settings, Instance.</Text>
          )}
          {settings && backupConfigured(settings) && <Status settings={settings} />}
          {settings && <Text className="px-1 text-row text-muted-foreground">Changing the schedule, backing up now and restoring stay on the web.</Text>}
        </View>
      </ScreenScroll>
    </Screen>
  );
};
