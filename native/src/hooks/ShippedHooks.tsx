import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { requires } from "@nexul/client-core/requires";
import type { Shipped, ShippedWindow } from "@nexul/client-core/shipped";
import { pauseReads } from "@nexul/client-core/pausedReads";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";

export const getShippedKey = "getShipped";
export const getShippedDigestKey = "getShippedDigest";

// A past week reads the same until someone's access changes, so no frame refreshes it; the screen refetches on open.
export const useFetchShipped = (projectId: string | undefined, window: ShippedWindow | undefined) =>
  useQuery({
    queryKey: [getShippedKey, projectId, window],
    queryFn: () =>
      api.get<Shipped>(
        `/api/projects/${encodeURIComponent(projectId ?? "")}/shipped?since=${encodeURIComponent(window?.since ?? "")}&until=${encodeURIComponent(window?.until ?? "")}`,
      ),
    enabled: !!projectId && !!window,
  });

// The switch is the viewer's own; its frame reaches only their devices.
const shippedDigestQuery = defineQuery({
  key: getShippedDigestKey,
  fetch: () => api.get<{ on: boolean }>("/api/notifications/shipped-digest"),
  refreshes: { "notification.shipped_digest_changed": "all" },
});

export const useFetchShippedDigest = () => useQuery(shippedDigestQuery.options());

// The switch moves at once and goes back if the server refuses; a read still out is cancelled so its older answer can't flip it back.
export const useSetShippedDigest = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", (on: boolean) => api.put<{ on: boolean }>("/api/notifications/shipped-digest", { on })),
    onMutate: async (on) => {
      const askAgain = await pauseReads(client, { queryKey: [getShippedDigestKey] });
      const previous = client.getQueryData<{ on: boolean }>([getShippedDigestKey]);
      client.setQueryData([getShippedDigestKey], { on });
      return { previous, askAgain };
    },
    onError: (_error, _on, context) => client.setQueryData([getShippedDigestKey], context?.previous),
    onSuccess: (state) => client.setQueryData([getShippedDigestKey], state),
    onSettled: (_state, _error, _on, context) => context?.askAgain(),
  });
};
