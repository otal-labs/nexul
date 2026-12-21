import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import type { Shipped, ShippedWindow } from "@nexul/client-core/shipped";

export const getShippedKey = "getShipped";
export const getShippedDigestKey = "getShippedDigest";

/** What shipped in a project over window, the server's last seven days without one. */
export const useFetchShipped = (projectId: string, window?: ShippedWindow) =>
  useQuery({
    queryKey: [getShippedKey, projectId, window],
    queryFn: async () => (await api.get<Shipped>(`/api/projects/${encodeURIComponent(projectId)}/shipped`, { params: window })).data,
    enabled: !!projectId,
  });

export const useFetchShippedDigest = () =>
  useQuery({
    queryKey: [getShippedDigestKey],
    queryFn: async () => (await api.get<{ on: boolean }>("/api/notifications/shipped-digest")).data,
  });

export const useSetShippedDigest = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async (on: boolean) => (await api.put<{ on: boolean }>("/api/notifications/shipped-digest", { on })).data),
    onSuccess: (state) => client.setQueryData([getShippedDigestKey], state),
    onError: (error) => toast.error(errorMessage(error)),
  });
};
