import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import type { Live, LiveFollower } from "@/lib/live";
import { modelServicePatch, type ModelServicePatch } from "@/models/ModelService";
import type { SearchIndex } from "@/models/SearchIndex";

export const getSearchIndexKey = "searchIndex";

export const useSearchIndex = () =>
  useQuery({
    queryKey: [getSearchIndexKey],
    queryFn: async () => (await api.get<SearchIndex>("/api/instance/search-index")).data,
  });

export const useSaveSearchIndex = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("instance:write", async (patch: ModelServicePatch) => (await api.put<SearchIndex>("/api/instance/search-index", patch)).data),
    onSuccess: (data) => client.setQueryData([getSearchIndexKey], data),
  });
};

export const useRemoveSearchIndex = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("instance:write", async () => (await api.delete<SearchIndex>("/api/instance/search-index")).data),
    onSuccess: (data) => {
      toast.success("Search by meaning is off");
      client.setQueryData([getSearchIndexKey], data);
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// Sends one word to the address as typed; nothing is saved.
export const useTestSearchIndex = () =>
  requires("instance:write", async (_check: string, data: Record<string, string>) => {
    const { took_ms: took } = (await api.post<{ dims: number; took_ms: number }>("/api/instance/search-index/test", modelServicePatch(data))).data;
    return `Answered in ${took} ms`;
  });

export const searchIndexFollower: LiveFollower = {
  "instance.search_index_changed": (_payload: unknown, { client }: Live) => client.invalidateQueries({ queryKey: [getSearchIndexKey] }),
};
