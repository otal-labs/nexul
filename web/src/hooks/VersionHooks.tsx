import { useQuery, type QueryClient } from "@tanstack/react-query";

import { api } from "@/api/client";
import { queryClient } from "@/lib/queryClient";
import type { Version } from "@/models/Version";
import { type ServerStart, useServerUpdateStore } from "@/stores/serverUpdateStore";

export const getServerVersionKey = "serverVersion";

// The version this tab first loaded; compared against later reconnect fetches to catch an upgrade
// that happened underneath the open tab.
let firstVersion: string | null = null;
let reloadPromptShown = false;

export const useServerVersion = (enabled = true) =>
  useQuery({
    queryKey: [getServerVersionKey],
    queryFn: async () => {
      const data = (await api.get<Version>("/api/version")).data;
      if (firstVersion === null) firstVersion = data.version;
      return data;
    },
    staleTime: 5 * 60 * 1000,
    retry: false,
    enabled,
  });

export const shouldPromptReload = (initial: string | null, current: string): boolean =>
  initial !== null && initial !== current;

// Called on every live-events reconnect: refetches /api/version and, the first time it differs from
// the version this tab started with, raises the update banner instead of leaving stale code running against
// an upgraded server. staleTime 0 because the server may have restarted since the cached read.
export const notifyIfServerUpdated = async (queryClient: QueryClient) => {
  const data = await queryClient.fetchQuery({
    queryKey: [getServerVersionKey],
    queryFn: async () => (await api.get<Version>("/api/version")).data,
    staleTime: 0,
  });
  if (firstVersion === null) firstVersion = data.version;
  if (reloadPromptShown || !shouldPromptReload(firstVersion, data.version)) return;
  reloadPromptShown = true;
  useServerUpdateStore.getState().setPending(data.version);
};

// Asks a starting server how far it has got until it serves, then hands over to the updated-version check.
export const pollServerStart = async (queryClient: QueryClient) => {
  const res = await api.get<{ starting?: ServerStart }>("/api/starting", { validateStatus: () => true }).catch(() => null);
  if (res === null || res.status >= 500) {
    if (res?.data?.starting) useServerUpdateStore.getState().setStarting(res.data.starting);
    return null;
  }
  useServerUpdateStore.getState().setStarting(null);
  await notifyIfServerUpdated(queryClient);
  return null;
};

export const useServerStartPoll = (enabled: boolean) => {
  useQuery({ queryKey: ["serverStart"], queryFn: () => pollServerStart(queryClient), enabled, refetchInterval: 1000, retry: false, gcTime: 0 });
};
