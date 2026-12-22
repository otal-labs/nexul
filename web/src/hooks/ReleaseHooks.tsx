import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { RELEASE_LIST_LIMIT, RELEASE_TICKET_LIMIT, releaseListsTicket } from "@nexul/client-core/releases";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { followEach, refetchHolding, type LiveFollower } from "@/lib/live";
import type { ListedRelease, Page, Release, ReleaseEntry } from "@/models/Release";

export const getReleasesKey = "getReleases";
export const getReleaseKey = "getRelease";
export const getReleaseTicketsKey = "getReleaseTickets";
export const getTicketReleaseKey = "getTicketRelease";

export const useFetchReleases = (projectId: string | undefined, archived = false) =>
  useQuery({
    queryKey: [getReleasesKey, projectId, archived],
    queryFn: async () =>
      (await api.get<Page<Release>>("/api/releases", { params: { project_id: projectId, archived, limit: RELEASE_LIST_LIMIT } })).data,
    enabled: !!projectId,
  });

export const useFetchRelease = (id: string | undefined) =>
  useQuery({
    queryKey: [getReleaseKey, id],
    queryFn: async () => (await api.get<Release>(`/api/releases/${id}`)).data,
    enabled: !!id,
  });

export const useFetchReleaseTickets = (id: string | undefined) =>
  useQuery({
    queryKey: [getReleaseTicketsKey, id],
    queryFn: async () => (await api.get<Page<ReleaseEntry>>(`/api/releases/${id}/tickets`, { params: { limit: RELEASE_TICKET_LIMIT } })).data,
    enabled: !!id,
  });

// The release a ticket is in, or null.
export const useFetchTicketRelease = (ticketId: string | undefined) =>
  useQuery({
    queryKey: [getTicketReleaseKey, ticketId],
    queryFn: async () => (await api.get<Release | null>(`/api/tickets/${ticketId}/release`)).data,
    enabled: !!ticketId,
  });

const refetchRelease = (client: QueryClient, release: Pick<Release, "id" | "project_id">) =>
  Promise.all([
    client.invalidateQueries({ queryKey: [getReleasesKey, release.project_id] }),
    client.invalidateQueries({ queryKey: [getReleaseKey, release.id], exact: true }),
  ]);

// A deleted release leaves its lists and its tickets' Release rows; its own page keeps what it showed until it is left.
const forgetRelease = (client: QueryClient, release: Pick<Release, "id" | "project_id">) =>
  Promise.all([
    client.invalidateQueries({ queryKey: [getReleasesKey, release.project_id] }),
    refetchHolding<Release | null>(client, [getTicketReleaseKey], (held) => held?.id === release.id),
  ]);

interface CreateRelease {
  project_id: string;
  name: string;
  date: string;
}

export const useCreateRelease = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:write", async (input: CreateRelease) => (await api.post<Release>("/api/releases", input)).data),
    onSuccess: async (release) => {
      await refetchRelease(client, release);
      toast.success(`Added release ${release.name}`);
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

interface UpdateRelease {
  id: string;
  name?: string;
  date?: string;
  state?: Release["state"];
  archived?: boolean;
}

export const useUpdateRelease = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:write", async ({ id, ...patch }: UpdateRelease) => (await api.patch<Release>(`/api/releases/${id}`, patch)).data),
    onSuccess: (release) => refetchRelease(client, release),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useDeleteRelease = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:delete", async ({ id }: Pick<Release, "id" | "project_id">) => api.delete(`/api/releases/${id}`)),
    onSuccess: (_, release) => forgetRelease(client, release),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// Lists the release's tickets into a new doc; message says how many were left out because not every reader may open them.
export const useListReleaseIntoDoc = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:write", async (id: string) => (await api.post<ListedRelease>(`/api/releases/${id}/notes`)).data),
    onSuccess: async (release) => {
      await refetchRelease(client, release);
      toast.success("Listed its tickets into a doc", release.message ? { description: release.message } : undefined);
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

interface SetTicketRelease {
  ticketId: string;
  releaseId: string;
}

export const useSetTicketRelease = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:write", async ({ ticketId, releaseId }: SetTicketRelease) =>
      (await api.put<Release | null>(`/api/tickets/${ticketId}/release`, { release_id: releaseId })).data,
    ),
    onSuccess: (_, { ticketId }) =>
      Promise.all([
        client.invalidateQueries({ queryKey: [getTicketReleaseKey, ticketId], exact: true }),
        client.invalidateQueries({ queryKey: [getReleaseTicketsKey] }),
      ]),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

interface ReleaseFrame {
  release: Pick<Release, "id" | "project_id">;
  ticket_id?: string;
}

interface TicketFrame {
  ticket: { id: string };
}

const refetchListing = (client: QueryClient, ticketId: string) =>
  refetchHolding<Page<ReleaseEntry>>(client, [getReleaseTicketsKey], (page) => releaseListsTicket(page, ticketId));

export const releaseFollower: LiveFollower = {
  ...followEach(["release.created", "release.updated", "release.shipped"], ({ release, ticket_id }: ReleaseFrame, { client }) =>
    Promise.all([
      refetchRelease(client, release),
      ticket_id && client.invalidateQueries({ queryKey: [getReleaseTicketsKey, release.id], exact: true }),
      ticket_id && client.invalidateQueries({ queryKey: [getTicketReleaseKey, ticket_id], exact: true }),
    ]),
  ),
  "release.deleted": async ({ release }: ReleaseFrame, { client }) => {
    await Promise.all([forgetRelease(client, release), client.invalidateQueries({ queryKey: [getReleaseKey, release.id], exact: true })]);
  },
  ...followEach(["ticket.updated", "ticket.status_changed", "ticket.developer_changed", "ticket.finished"], ({ ticket }: TicketFrame, { client }) =>
    refetchListing(client, ticket.id),
  ),
  "ticket.deleted": ({ id }: { id: string }, { client }) => refetchListing(client, id),
};
