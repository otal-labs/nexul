import { useQuery } from "@tanstack/react-query";

import type { BackupPage, BackupSettings } from "@nexul/client-core/backups";

import { api } from "@/api/client";
import { useHasInstancePermission } from "@/hooks/AuthHooks";
import { defineQuery } from "@/lib/liveQuery";

export const getBackupSettingsKey = "getBackupSettings";
export const getNewestBackupKey = "getNewestBackup";

// A restore's state and a waiting proposal ride on the settings, so their frames reread them too.
const backupSettingsQuery = defineQuery({
  key: getBackupSettingsKey,
  fetch: () => api.get<BackupSettings>("/api/instance/backups/settings"),
  refreshes: { "instance.backup_settings_changed": "all", "instance.restore_changed": "all", "instance.backup_proposal_changed": "all" },
  kept: false,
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

// The menu's places for the instance's settings (Backups, Play traces) are for whoever may read them; the server still answers the screens for everyone else with a 403.
export const useShowInstanceRows = (): boolean => useHasInstancePermission("instance:read");
