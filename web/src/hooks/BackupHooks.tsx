import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import type { Backup, BackupPage, BackupProposal, BackupSettings, RestoreState } from "@nexul/client-core/backups";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import { followEach, type Live, type LiveFollower } from "@/lib/live";
import { backupBucketPatch, type BackupSettingsPatch } from "@/models/Backup";

export const getBackupSettingsKey = "backupSettings";
export const getBackupsKey = "backups";

export const useBackupSettings = () =>
  useQuery({
    queryKey: [getBackupSettingsKey],
    queryFn: async () => (await api.get<BackupSettings>("/api/instance/backups/settings")).data,
  });

// The newest fifty: retention keeps the list shorter than that unless Keep was raised past it.
export const useBackups = () =>
  useQuery({
    queryKey: [getBackupsKey],
    queryFn: async () => (await api.get<BackupPage>("/api/instance/backups", { params: { limit: 50 } })).data,
  });

// The refused reason (a bucket that cannot be reached, Keep out of range) comes back for the form's toast.
export const useSaveBackupSettings = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("instance:write", async (patch: BackupSettingsPatch) => (await api.put<BackupSettings>("/api/instance/backups/settings", patch)).data),
    onSuccess: (data) => {
      client.setQueryData([getBackupSettingsKey], data);
      // A bucket just saved may already hold backups, which joined the list.
      return client.invalidateQueries({ queryKey: [getBackupsKey] });
    },
  });
};

export const useRemoveBackupSettings = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("instance:write", async () => (await api.delete<BackupSettings>("/api/instance/backups/settings")).data),
    onSuccess: (data) => {
      toast.success("Backup settings removed");
      client.setQueryData([getBackupSettingsKey], data);
      return client.invalidateQueries({ queryKey: [getBackupsKey] });
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// A refusal rereads the settings, so the card shows what the proposal or the settings have become.
const useDecideProposal = (decide: (proposal: BackupProposal) => Promise<BackupSettings>) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: decide,
    onSuccess: (data) => {
      client.setQueryData([getBackupSettingsKey], data);
      return client.invalidateQueries({ queryKey: [getBackupsKey] });
    },
    onError: (error) => {
      toast.error(errorMessage(error));
      return client.invalidateQueries({ queryKey: [getBackupSettingsKey] });
    },
  });
};

export const useApproveBackupProposal = () =>
  useDecideProposal(
    requires("instance:write", async ({ id, settings_revision }: BackupProposal) =>
      (await api.post<BackupSettings>(`/api/instance/backups/proposals/${id}/approve`, { settings_revision })).data,
    ),
  );

export const useDismissBackupProposal = () =>
  useDecideProposal(
    requires("instance:write", async ({ id }: BackupProposal) => (await api.delete<BackupSettings>(`/api/instance/backups/proposals/${id}`)).data),
  );

// One named check of the bucket form's values; nothing is saved.
export const useVerifyBackupCheck = () =>
  requires("instance:write", (check: string, data: Record<string, string>) =>
    api.post<{ detail?: string } | undefined>("/api/instance/backups/settings/verify", backupBucketPatch(data), { params: { check } }).then((r) => r.data?.detail),
  );

// The row it starts arrives as a frame, so no success toast: the running row is the answer.
export const useRunBackup = () =>
  useChange({
    mutationFn: requires("instance:write", async () => (await api.post<Backup>("/api/instance/backups")).data),
    refresh: [[getBackupsKey]],
  });

export const useRestoreBackup = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("instance:restore", async ({ id, confirm }: { id: string; confirm: string }) =>
      (await api.post<RestoreState>(`/api/instance/backups/${id}/restore`, { confirm })).data,
    ),
    onSuccess: () => client.invalidateQueries({ queryKey: [getBackupSettingsKey] }),
  });
};

const refetchBackups = (_payload: unknown, { client }: Live) => client.invalidateQueries({ queryKey: [getBackupsKey] });
const refetchSettings = (_payload: unknown, { client }: Live) => client.invalidateQueries({ queryKey: [getBackupSettingsKey] });

// A backup's frame rereads the list instead of patching its row: a new row leads it and retention drops others in
// the same step, so only the server has the order. A restore's state and a waiting proposal are on the settings.
export const backupFollower: LiveFollower = {
  ...followEach(["instance.backup_started", "instance.backup_completed", "instance.backup_failed"], refetchBackups),
  "instance.backup_settings_changed": (payload: unknown, live) => Promise.all([refetchSettings(payload, live), refetchBackups(payload, live)]),
  "instance.restore_changed": refetchSettings,
  "instance.backup_proposal_changed": refetchSettings,
};
