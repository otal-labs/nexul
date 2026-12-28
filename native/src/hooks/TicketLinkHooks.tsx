import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import { requires } from "@nexul/client-core/requires";
import type { LinkedTicket, SubProgressByTicket } from "@nexul/client-core/ticketLinks";
import type { MergeResult } from "@nexul/client-core/ticketMerge";

import { api } from "@/api/client";
import { getTicketKey, getTicketsByProjectKey } from "@/hooks/TicketHooks";
import { defineQuery } from "@/lib/liveQuery";
import { recordQueries } from "@/lib/queryClient";
import type { TicketLinkSet } from "@/models/TicketLink";

export const getTicketLinkSetKey = "getTicketLinkSet";
export const getSubProgressKey = "getSubProgress";
export const getBlockersKey = "getBlockers";

// A link names both ends, so each end's cached set refetches and no other.
const bothEnds = {
  patch: (client: QueryClient, p: { link: { ticket_id: string; target_id: string } }) => {
    void client.invalidateQueries({ queryKey: [getTicketLinkSetKey, p.link.ticket_id], exact: true });
    void client.invalidateQueries({ queryKey: [getTicketLinkSetKey, p.link.target_id], exact: true });
  },
};

// A merge or un-merge moves links between the two tickets it names; a proposal changes only the duplicate's set.
const mergeEnds = {
  patch: (client: QueryClient, p: { ticket_id: string; into_id: string }) => {
    void client.invalidateQueries({ queryKey: [getTicketLinkSetKey, p.ticket_id], exact: true });
    void client.invalidateQueries({ queryKey: [getTicketLinkSetKey, p.into_id], exact: true });
  },
};

// A set shows its tickets' titles and whether they are done, so a change to one refetches the sets that name it.
const naming = {
  patch: (client: QueryClient, p: { ticket: { id: string } }) =>
    void client.invalidateQueries({
      queryKey: [getTicketLinkSetKey],
      predicate: (q) => {
        const set = q.state.data as TicketLinkSet | undefined;
        return !!set && [set.parent, ...set.children, set.merged_into, ...(set.merged_from ?? []), set.merge_proposed_into].some((t) => t?.id === p.ticket.id);
      },
    }),
};

// A set marks each ticket done by its column's stage, so a column that changes stage or goes refetches the sets with a ticket in it.
const inStatus = (client: QueryClient, statusId: string, stageMayMove: boolean) =>
  void client.invalidateQueries({
    queryKey: [getTicketLinkSetKey],
    predicate: (q) => {
      const set = q.state.data as TicketLinkSet | undefined;
      return stageMayMove && !!set && (set.parent?.status === statusId || set.children.some((c) => c.status === statusId));
    },
  });

const ticketLinkSetQuery = defineQuery({
  key: getTicketLinkSetKey,
  fetch: (id: string | undefined) => api.get<TicketLinkSet>(`/api/tickets/${encodeURIComponent(id ?? "")}/ticket-links`),
  refreshes: {
    "ticket.link_created": bothEnds,
    "ticket.link_deleted": bothEnds,
    "ticket.merged": mergeEnds,
    "ticket.unmerged": mergeEnds,
    "ticket.merge_proposed": { key: (p) => p.ticket_id },
    "ticket.merge_dismissed": { key: (p) => p.ticket_id },
    "ticket.updated": naming,
    "ticket.status_changed": naming,
    "ticket.finished": naming,
    "ticket.deleted": "all",
    "ticket.project_changed": "all",
    "status.updated": { patch: (client, p) => inStatus(client, p.status.id, p.previous_kind !== p.status.kind) },
    "status.deleted": { patch: (client, p) => inStatus(client, p.status.id, true) },
  },
});

export const useFetchTicketLinkSet = (id: string | undefined) => useQuery({ ...ticketLinkSetQuery.options(id), enabled: !!id });

// The counts name parents, so only a parent link or a move of some ticket while a parent is on show changes them.
const recount = (client: QueryClient, mayMove = true) =>
  void client.invalidateQueries({
    queryKey: [getSubProgressKey],
    exact: true,
    predicate: (q) => mayMove && Object.keys((q.state.data as SubProgressByTicket | undefined) ?? {}).length > 0,
  });
const whileParents = { patch: (client: QueryClient) => recount(client) };

const parentLink = {
  patch: (client: QueryClient, p: { link: { kind: string } }) =>
    void client.invalidateQueries({ queryKey: [getSubProgressKey], exact: true, predicate: () => p.link.kind === "parent" }),
};

// One request per board, like the label colors: each parent row reads its count from the same map.
const subProgressQuery = defineQuery({
  key: getSubProgressKey,
  fetch: () => api.get<SubProgressByTicket>("/api/tickets/sub-progress"),
  refreshes: {
    "ticket.link_created": parentLink,
    "ticket.link_deleted": parentLink,
    "ticket.merged": "all",
    "ticket.unmerged": "all",
    "ticket.status_changed": whileParents,
    "ticket.deleted": whileParents,
    "ticket.project_changed": whileParents,
    // A child counts as done by its column's stage.
    "status.updated": { patch: (client, p) => recount(client, p.previous_kind !== p.status.kind) },
    "status.deleted": whileParents,
  },
});

export const useFetchSubProgress = (enabled: boolean) => useQuery({ ...subProgressQuery.options(), enabled });

const blockerLink = {
  patch: (client: QueryClient, p: { link: { kind: string } }) =>
    void client.invalidateQueries({ queryKey: [getBlockersKey], exact: true, predicate: () => p.link.kind === "blocked_by" }),
};

// A merged pull request finishes a blocker with only ticket.finished, so that refetches the map when the ticket blocks one.
const blockerFinished = {
  patch: (client: QueryClient, p: { ticket: { id: string } }) =>
    void client.invalidateQueries({
      queryKey: [getBlockersKey],
      exact: true,
      predicate: (q) => Object.values((q.state.data as Record<string, LinkedTicket[]> | undefined) ?? {}).some((list) => list.some((t) => t.id === p.ticket.id)),
    }),
};

// A ticket stays blocked until its blockers reach a done stage, so any move of a ticket or of a column's stage refetches the map.
const blockersQuery = defineQuery({
  key: getBlockersKey,
  fetch: () => api.get<Record<string, LinkedTicket[]>>("/api/tickets/blockers"),
  refreshes: {
    "ticket.link_created": blockerLink,
    "ticket.link_deleted": blockerLink,
    "ticket.merged": "all",
    "ticket.unmerged": "all",
    "ticket.status_changed": "all",
    "ticket.finished": blockerFinished,
    "ticket.deleted": "all",
    "status.updated": {
      patch: (client, p) =>
        void client.invalidateQueries({ queryKey: [getBlockersKey], exact: true, predicate: () => p.previous_kind !== p.status.kind }),
    },
    "status.deleted": "all",
  },
});

export const useFetchBlockers = (enabled: boolean) => useQuery({ ...blockersQuery.options(), enabled });

// A merge closes the duplicate and moves the links others hold, so both tickets, their sets and the board refetch; the
// frame does the same for everyone else, and this covers the phone that acted while its socket is down.
const mergeSettled = (client: QueryClient, ids: string[]) =>
  Promise.all([
    ...ids.flatMap((id) => [
      client.invalidateQueries({ queryKey: [getTicketLinkSetKey, id], exact: true }),
      client.invalidateQueries(recordQueries(getTicketKey, id)),
    ]),
    client.invalidateQueries({ queryKey: [getTicketsByProjectKey] }),
  ]);

export const useMergeTicket = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:write", ({ id, intoId }: { id: string; intoId: string }) =>
      api.post<MergeResult>(`/api/tickets/${id}/merge`, { into_id: intoId })),
    onSuccess: (_, { id, intoId }) => mergeSettled(client, [id, intoId]),
  });
};

export const useUnmergeTicket = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:write", ({ id }: { id: string; intoId: string }) => api.delete<unknown>(`/api/tickets/${id}/merge`)),
    onSuccess: (_, { id, intoId }) => mergeSettled(client, [id, intoId]),
  });
};

export const useDismissMerge = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:write", ({ id }: { id: string }) => api.delete<unknown>(`/api/tickets/${id}/merge-proposal`)),
    onSuccess: (_, { id }) => client.invalidateQueries({ queryKey: [getTicketLinkSetKey, id], exact: true }),
  });
};
