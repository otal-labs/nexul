import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { AxiosError } from "axios";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { getServerVersionKey } from "@/hooks/VersionHooks";
import { isUpgradeInProgress, type InstanceUpgrade, type InstanceUpgradeRecord } from "@/models/InstanceUpgrade";
import type { LiveFollower } from "@/lib/live";

export const getInstanceUpgradeKey = "instanceUpgrade";

export const useInstanceUpgrade = () =>
  useQuery({
    queryKey: [getInstanceUpgradeKey],
    queryFn: async () => (await api.get<InstanceUpgrade>("/api/instance/upgrade")).data,
    refetchInterval: ({ state: { data } }) => (isUpgradeInProgress(data?.upgrade ?? null) || data?.old_run_masking?.done === false ? 5000 : false),
    staleTime: 5 * 60 * 1000,
  });

export const useRequestInstanceUpgrade = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("instance:write", async () => {
      try {
        return (await api.post<InstanceUpgradeRecord>("/api/instance/upgrade")).data;
      } catch (err) {
        const reason = (err as AxiosError<{ reason: string }>).response?.data?.reason;
        throw new Error(reason || (err as Error).message, { cause: err });
      }
    }),
    onSuccess: () => toast.success("Upgrade started"),
    onError: (error) => toast.error(errorMessage(error)),
    onSettled: async () => {
      await client.invalidateQueries({ queryKey: [getInstanceUpgradeKey] });
      await client.invalidateQueries({ queryKey: [getServerVersionKey] });
    },
  });
};

// Asks GitHub past both caches, the server's and this tab's, for a release published in the last few minutes.
export const useRefreshInstanceUpgrade = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async () =>
      (await api.get<InstanceUpgrade>("/api/instance/upgrade", { params: { refresh: 1 } })).data,
    onSuccess: async (data) => {
      client.setQueryData([getInstanceUpgradeKey], data);
      await client.invalidateQueries({ queryKey: [getServerVersionKey] });
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const instanceUpgradeFollower: LiveFollower = {
  "instance.upgrade_changed": (_payload: unknown, { client }) =>
    Promise.all([client.invalidateQueries({ queryKey: [getInstanceUpgradeKey] }), client.invalidateQueries({ queryKey: [getServerVersionKey] })]),
};
