import type { DocChangeRequests } from "@nexul/client-core/docChanges";
import { requires } from "@nexul/client-core/requires";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { api } from "@/api/client";
import { getDocKey } from "@/hooks/DocHooks";
import { haptics } from "@/lib/haptics";
import { defineQuery } from "@/lib/liveQuery";

export const getDocChangeRequestsKey = "getDocChangeRequests";

// Every change frame names its doc; the request's text only comes from the list route.
const ofDoc = { record: (p: { doc: { id: string } }) => p.doc.id };

const docChangeRequestsQuery = defineQuery({
  key: getDocChangeRequestsKey,
  fetch: (id: string | undefined) => api.get<DocChangeRequests>(`/api/docs/${id}/change-requests`),
  refreshes: {
    "doc.change_proposed": ofDoc,
    "doc.change_accepted": ofDoc,
    "doc.change_declined": ofDoc,
    // A save moves the live text each request is shown against and can leave one stale; with none open there is nothing to refetch.
    "doc.updated": {
      patch: (client, p) =>
        void client.invalidateQueries({
          queryKey: [getDocChangeRequestsKey, p.doc.id],
          predicate: (query) => ((query.state.data as DocChangeRequests | undefined)?.open ?? 0) > 0,
        }),
    },
  },
});

export const useFetchDocChangeRequests = (id: string | undefined) => useQuery({ ...docChangeRequestsQuery.options(id), enabled: !!id });

// The decided request leaves the list at once; an accept also brings the doc's new version.
export const useDecideDocChange = (docId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("docs:write", ({ id, accept }: { id: string; accept: boolean }) =>
      api.post(`/api/docs/${docId}/change-requests/${id}/${accept ? "accept" : "decline"}`)),
    // Felt here, not at the card's call: the card leaves the list below and unmounts, which drops a per-call callback.
    onSuccess: async (_saved, { id, accept }) => {
      if (accept) haptics.success();
      if (!accept) haptics.warning();
      client.setQueryData<DocChangeRequests>([getDocChangeRequestsKey, docId], (c) =>
        c && { ...c, open: Math.max(0, c.open - 1), items: c.items.filter((item) => item.id !== id) });
      await Promise.all([
        client.invalidateQueries({ queryKey: [getDocChangeRequestsKey, docId] }),
        accept && client.invalidateQueries({ queryKey: [getDocKey, docId] }),
      ]);
    },
  });
};
