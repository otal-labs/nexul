import { useQuery } from "@tanstack/react-query";

import { hasPermission } from "@nexul/client-core/permissions";

import { api } from "@/api/client";
import { useFetchMe } from "@/hooks/AuthHooks";
import { defineQuery } from "@/lib/liveQuery";
import type { BackupPage, BackupSettings } from "@/models/Backup";

export const getBackupSettingsKey = "getBackupSettings";
export const getNewestBackupKey = "getNewestBackup";

// A restore's state rides on the settings, so its frame rereads them too.
const backupSettingsQuery = defineQuery({
  key: getBackupSettingsKey,
  fetch: () => api.get<BackupSettings>("/api/instance/backups/settings"),
  refreshes: { "instance.backup_settings_changed": "all", "instance.restore_changed": "all" },
});

export const useFetchBackupSettings = () => useQuery(backupSettingsQuery.options());

// Only the newest backup is shown; a backup's frame rereads it, and so does a new bucket, which may hold older copies.
const newestBackupQuery = defineQuery({
  key: getNewestBackupKey,
  fetch: () => api.get<BackupPage>("/api/instance/backups?limit=1"),
  refreshes: {
    "instance.backup_started": "all",
    "instance.backup_completed": "all",
    "instance.backup_failed": "all",
    "instance.backup_settings_changed": "all",
  },
});

export const useFetchNewestBackup = () => useQuery(newestBackupQuery.options());

// The More row is for whoever may read the instance's settings; the server still answers the screen for everyone else with a 403.
export const useShowBackupsRow = (): boolean => {
  const { data: me } = useFetchMe(true);
  return me?.instance_owner === true || hasPermission(me?.instance_permissions, "instance:read");
};
