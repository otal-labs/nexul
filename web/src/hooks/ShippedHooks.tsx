import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { followEach, refetchHolding, type LiveFollower } from "@/lib/live";
import type { Ticket } from "@/models/Ticket";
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

const refetchListing = (client: QueryClient, ids: string[]) =>
  refetchHolding(client, [getShippedKey], ({ tickets }: Shipped) => tickets.some((t) => ids.includes(t.id)));

export const shippedFollower: LiveFollower = {
  // A finished or moved ticket may join its project's list or leave it.
  ...followEach(["ticket.finished", "ticket.status_changed"], ({ ticket }: { ticket: Ticket }, { client }) =>
    client.invalidateQueries({ queryKey: [getShippedKey, ticket.project_id] }),
  ),
  // A body save arrives every few seconds, so only another title rereads the list.
  "ticket.updated": ({ ticket }: { ticket: Ticket }, { client }) =>
    refetchHolding(client, [getShippedKey], ({ tickets }: Shipped) => tickets.some((t) => t.id === ticket.id && t.title !== ticket.title)),
  "ticket.deleted": ({ id }: { id: string }, { client }) => refetchListing(client, [id]),
  "ticket.evidence_changed": ({ ticket_id: id }: { ticket_id: string }, { client }) => refetchListing(client, [id]),
  "ticket.project_changed": ({ ticket_id: id }: { ticket_id: string }, { client }) => refetchListing(client, [id]),
  ...followEach(["ticket.merged", "ticket.unmerged"], ({ ticket_id, into_id }: { ticket_id: string; into_id: string }, { client }) =>
    refetchListing(client, [ticket_id, into_id]),
  ),
};

// Reaches only the switch's owner, so their other tabs follow a change from the phone.
export const shippedDigestFollower: LiveFollower = {
  "notification.shipped_digest_changed": (_payload: unknown, { client }) => client.invalidateQueries({ queryKey: [getShippedDigestKey] }),
};
