import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import type { LiveFollower } from "@/lib/live";
import type { DocShareLink } from "@/models/DocShareLink";

export const getDocShareLinksKey = "getDocShareLinks";

export const useFetchDocShareLinks = (docId: string) =>
  useQuery({
    queryKey: [getDocShareLinksKey, docId],
    queryFn: async () => (await api.get<DocShareLink[]>(`/api/docs/${docId}/share-links`)).data,
  });

// The answer is the one time the link's address is shown; the caller keeps it on screen.
export const useCreateDocShareLink = (docId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("docs:publish", async (days: number) => (await api.post<DocShareLink>(`/api/docs/${docId}/share-links`, { expires_in_days: days })).data),
    onSuccess: () => client.invalidateQueries({ queryKey: [getDocShareLinksKey, docId] }),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useRevokeDocShareLink = (docId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("docs:publish", async (linkId: string) => api.post(`/api/docs/${docId}/share-links/${linkId}/revoke`)),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: [getDocShareLinksKey, docId] });
      toast.success("Link revoked");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

interface ShareLinkPayload {
  link: { doc_id: string };
}

// A link made or revoked elsewhere refetches only that doc's list.
export const docShareLinkFollower: LiveFollower = {
  "doc.share_link.created": ({ link }: ShareLinkPayload, { client }) => client.invalidateQueries({ queryKey: [getDocShareLinksKey, link.doc_id] }),
  "doc.share_link.revoked": ({ link }: ShareLinkPayload, { client }) => client.invalidateQueries({ queryKey: [getDocShareLinksKey, link.doc_id] }),
};
