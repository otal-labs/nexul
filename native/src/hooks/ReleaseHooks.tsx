import { useQuery, type QueryClient } from "@tanstack/react-query";

import { RELEASE_LIST_LIMIT, RELEASE_TICKET_LIMIT, releaseListsTicket } from "@nexul/client-core/releases";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";
import type { Release, ReleaseEntry, ReleasePage } from "@/models/Release";

export const getReleasesKey = "getReleases";
export const getReleaseKey = "getRelease";
export const getReleaseTicketsKey = "getReleaseTickets";
export const getTicketReleaseKey = "getTicketRelease";

const releasesQuery = defineQuery({
  key: getReleasesKey,
  fetch: (projectId: string | undefined) =>
    api.get<ReleasePage<Release>>(`/api/releases?project_id=${encodeURIComponent(projectId ?? "")}&limit=${RELEASE_LIST_LIMIT}`),
  refreshes: {
    "release.created": { key: (p) => p.release.project_id },
    "release.updated": { key: (p) => p.release.project_id },
    "release.shipped": { key: (p) => p.release.project_id },
  },
});

export const useFetchReleases = (projectId: string | undefined) => useQuery({ ...releasesQuery.options(projectId), enabled: !!projectId });

const releaseQuery = defineQuery({
  key: getReleaseKey,
  fetch: (id: string | undefined) => api.get<Release>(`/api/releases/${id}`),
  refreshes: {
    "release.updated": { record: (p) => p.release.id },
    "release.shipped": { record: (p) => p.release.id },
  },
});

export const useFetchRelease = (id: string | undefined) => useQuery({ ...releaseQuery.options(id), enabled: !!id });

// A frame that names a ticket joining or leaving refetches that release's list; a ticket's own change refetches every
// open list that holds it, since a list carries its title and developer.
const refetchListing = (client: QueryClient, ticketId: string) => {
  const holding = client
    .getQueriesData<ReleasePage<ReleaseEntry>>({ queryKey: [getReleaseTicketsKey] })
    .filter(([, page]) => releaseListsTicket(page, ticketId));
  return Promise.all(holding.map(([queryKey]) => client.invalidateQueries({ queryKey, exact: true })));
};

const refetchJoined = (client: QueryClient, p: { release: { id: string }; ticket_id?: string }) =>
  void (p.ticket_id && client.invalidateQueries({ queryKey: [getReleaseTicketsKey, p.release.id], exact: true }));

const releaseTicketsQuery = defineQuery({
  key: getReleaseTicketsKey,
  fetch: (id: string | undefined) => api.get<ReleasePage<ReleaseEntry>>(`/api/releases/${id}/tickets?limit=${RELEASE_TICKET_LIMIT}`),
  refreshes: {
    "release.created": { patch: refetchJoined },
    "release.updated": { patch: refetchJoined },
    "release.shipped": { patch: refetchJoined },
    "ticket.updated": { patch: (client, p) => void refetchListing(client, p.ticket.id) },
    "ticket.status_changed": { patch: (client, p) => void refetchListing(client, p.ticket.id) },
    "ticket.developer_changed": { patch: (client, p) => void refetchListing(client, p.ticket.id) },
    "ticket.finished": { patch: (client, p) => void refetchListing(client, p.ticket.id) },
    "ticket.deleted": { patch: (client, p) => void refetchListing(client, p.id) },
  },
});

export const useFetchReleaseTickets = (id: string | undefined) => useQuery({ ...releaseTicketsQuery.options(id), enabled: !!id });

// The release a ticket is in, or null; a frame naming the ticket refetches it, and a rename or ship refetches them all.
const ticketReleaseQuery = defineQuery({
  key: getTicketReleaseKey,
  fetch: (ticketId: string | undefined) => api.get<Release | null>(`/api/tickets/${ticketId}/release`),
  refreshes: {
    "release.created": { key: (p) => p.ticket_id },
    "release.updated": { key: (p) => p.ticket_id },
    "release.shipped": { key: (p) => p.ticket_id },
  },
});

export const useFetchTicketRelease = (ticketId: string | undefined) => useQuery({ ...ticketReleaseQuery.options(ticketId), enabled: !!ticketId });
