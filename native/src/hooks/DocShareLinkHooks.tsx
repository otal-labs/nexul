import { requires } from "@nexul/client-core/requires";
import type { DocShareLink } from "@nexul/client-core/docSharing";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";

export const getDocShareLinksKey = "getDocShareLinks";

// A link made or revoked elsewhere refetches only its doc's list; the frame never holds the address.
const ofDoc = { key: (p: { link: { doc_id: string } }) => p.link.doc_id };

const docShareLinksQuery = defineQuery({
  key: getDocShareLinksKey,
  fetch: (docId: string | undefined) => api.get<DocShareLink[]>(`/api/docs/${docId}/share-links`),
  refreshes: { "doc.share_link.created": ofDoc, "doc.share_link.revoked": ofDoc },
  kept: false,
});

export const useFetchDocShareLinks = (docId: string | undefined) => useQuery({ ...docShareLinksQuery.options(docId), enabled: !!docId });

// The answer is the one time the address is shown; the caller keeps it on screen.
export const useCreateDocShareLink = (docId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("docs:publish", (days: number) => api.post<DocShareLink>(`/api/docs/${docId}/share-links`, { expires_in_days: days })),
    onSuccess: () => client.invalidateQueries({ queryKey: [getDocShareLinksKey, docId] }),
  });
};

// The revoked link leaves the list at once.
export const useRevokeDocShareLink = (docId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("docs:publish", (linkId: string) => api.post(`/api/docs/${docId}/share-links/${linkId}/revoke`)),
    onSuccess: (_done, linkId) => {
      client.setQueryData<DocShareLink[]>([getDocShareLinksKey, docId], (links) => links?.filter((l) => l.id !== linkId));
      return client.invalidateQueries({ queryKey: [getDocShareLinksKey, docId] });
    },
  });
};
