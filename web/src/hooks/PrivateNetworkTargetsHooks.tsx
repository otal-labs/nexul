import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import type { LiveFollower } from "@/lib/live";
import type { PrivateNetworkTargets } from "@/models/PrivateNetworkTargets";

export const getPrivateNetworkTargetsKey = "privateNetworkTargets";

export const usePrivateNetworkTargets = () =>
  useQuery({
    queryKey: [getPrivateNetworkTargetsKey],
    queryFn: async () => (await api.get<PrivateNetworkTargets>("/api/instance/private-network-targets")).data,
  });

export const privateNetworkTargetsFollower: LiveFollower = {
  "instance.private_targets_changed": (_payload: unknown, { client }) => client.invalidateQueries({ queryKey: [getPrivateNetworkTargetsKey] }),
};

export const useSetPrivateNetworkTargets = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("instance:write", async (enabled: boolean) =>
      (await api.put<PrivateNetworkTargets>("/api/instance/private-network-targets", { enabled })).data),
    onSuccess: (data) => client.setQueryData([getPrivateNetworkTargetsKey], data),
    onError: (error) => toast.error(errorMessage(error)),
  });
};
