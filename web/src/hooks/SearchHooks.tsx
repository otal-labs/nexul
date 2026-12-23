import { keepPreviousData, useQuery } from "@tanstack/react-query";

import type { SearchFound, SearchKind } from "@nexul/client-core/search";

import { api } from "@/api/client";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { pause } from "@/lib/pause";

export const searchWorkspaceKey = "searchWorkspace";

// The selected workspace's search, over every kind or one, fetched once typing pauses for 150ms. The words answer first;
// when the server says more may come by meaning, a second request waits for it and its answer takes the first one's place.
export const useSearchWorkspace = (text: string, kind?: SearchKind, limit = 5) => {
  const q = text.trim();
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const params = { q, workspace_id: workspaceId, limit, ...(kind && { kind }) };
  const words = useQuery({
    queryKey: [searchWorkspaceKey, params],
    enabled: q.length >= 2 && !!workspaceId,
    placeholderData: keepPreviousData,
    queryFn: async ({ signal }) => {
      await pause(150, signal);
      return (await api.get<SearchFound>("/api/search", { params: { ...params, meaning: "later" }, signal })).data;
    },
  });
  const byMeaning = useQuery({
    queryKey: [searchWorkspaceKey, params, "wait"],
    enabled: !words.isPlaceholderData && words.data?.meaning_later === true,
    queryFn: async ({ signal }) => (await api.get<SearchFound>("/api/search", { params: { ...params, meaning: "wait" }, signal })).data,
  });
  return {
    data: words.isPlaceholderData ? words.data : (byMeaning.data ?? words.data),
    error: words.error,
    // Until both have answered, so an empty first answer is not yet "nothing found".
    isFetching: words.isFetching || byMeaning.isFetching,
    isPending: words.isPending,
    isPlaceholderData: words.isPlaceholderData,
  };
};
