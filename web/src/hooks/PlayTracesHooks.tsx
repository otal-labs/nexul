import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import type { PlayTraces } from "@nexul/client-core/playTraces";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import type { LiveFollower } from "@/lib/live";

export const getPlayTracesKey = "playTraces";

export const usePlayTraces = () =>
  useQuery({
    queryKey: [getPlayTracesKey],
    queryFn: async () => (await api.get<PlayTraces>("/api/instance/play-traces")).data,
  });

export const useSetPlayTraces = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("instance:write", async (enabled: boolean) => (await api.put<PlayTraces>("/api/instance/play-traces", { enabled })).data),
    onSuccess: (data) => client.setQueryData([getPlayTracesKey], data),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const playTracesFollower: LiveFollower = {
  "instance.play_traces_changed": (_payload: unknown, { client }) => client.invalidateQueries({ queryKey: [getPlayTracesKey] }),
};
