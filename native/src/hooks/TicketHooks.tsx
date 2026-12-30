import { queryOptions, useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";

import { createAfterBurst, burstQuietMs } from "@nexul/client-core/afterBurst";
import { isDone, isOpenTicketsKey, keepDoneOnScreen, openTicketsKey } from "@nexul/client-core/openTickets";
import { requires } from "@nexul/client-core/requires";
import { pauseReads } from "@nexul/client-core/pausedReads";
import { isOlderCopy, keepPlace, moveTicketInList, type TicketMove } from "@nexul/client-core/ticketOrder";

import { api } from "@/api/client";
import { getProjectStatusesKey } from "@/hooks/StatusHooks";
import { keptOptions } from "@/lib/keptAnswers";
import { defineQuery } from "@/lib/liveQuery";
import { recordQueries } from "@/lib/queryClient";
import type { BoardStatus } from "@/models/Status";
import type { Ticket } from "@/models/Ticket";

export const getTicketsByProjectKey = "getTicketsByProject";
export const getTicketKey = "getTicket";
export const getTicketCountsKey = "getTicketCounts";

// A frame or a write's answer carries the whole ticket; a payload without one refetches the entries it names, else all.
const whole = (ticket: Partial<Ticket> | undefined): ticket is Ticket => !!ticket?.id && !!ticket.updated_at;

// The project's list takes the ticket in place and any other project's list drops it; a list that doesn't hold it yet
// refetches for the server's order. A copy older than the one shown (a frame trailing a save) is ignored.
const takeIntoLists = (client: QueryClient, ticket: Partial<Ticket> | undefined) => {
  if (!whole(ticket)) return void client.invalidateQueries({ queryKey: ticket?.project_id ? [getTicketsByProjectKey, ticket.project_id] : [getTicketsByProjectKey] });
  const listKey = [getTicketsByProjectKey, ticket.project_id];
  for (const queryKey of [listKey, openTicketsKey(listKey)]) {
    const own = client.getQueryData<Ticket[]>(queryKey);
    // The open tickets keep a card that moves to a done column, but aren't read for one they don't hold.
    const elsewhere = isOpenTicketsKey(queryKey) && isDone(ticket, client.getQueryData<BoardStatus[]>([getProjectStatusesKey, ticket.project_id]));
    if (own && !elsewhere && !own.some((t) => t.id === ticket.id)) void client.invalidateQueries({ queryKey, exact: true });
  }
  const listed = { ...ticket, body: "" };
  client.setQueriesData<Ticket[]>({ queryKey: listKey }, (list) => {
    const held = list?.find((t) => t.id === ticket.id);
    if (!list || !held || isOlderCopy(ticket, held)) return list;
    return list.map((t) => (t.id === ticket.id ? keepPlace(listed, t) : t));
  });
  client.setQueriesData<Ticket[]>({ queryKey: [getTicketsByProjectKey], predicate: (q) => q.queryKey[1] !== ticket.project_id }, (list) =>
    list?.some((t) => t.id === ticket.id) ? list.filter((t) => t.id !== ticket.id) : list,
  );
};

const takeIntoRecord = (client: QueryClient, ticket: Partial<Ticket> | undefined) => {
  if (!whole(ticket)) return void client.invalidateQueries(ticket?.id ? recordQueries(getTicketKey, ticket.id) : { queryKey: [getTicketKey] });
  // claim is absent once released, so the merge must not keep the old one.
  client.setQueriesData<Ticket>(recordQueries(getTicketKey, ticket.id), (old) => (old && !isOlderCopy(ticket, old) ? { ...old, ...ticket, claim: ticket.claim } : old));
};

// Every view holding the ticket takes the copy a write answered with, so a move or an assignment refetches nothing.
export const takeTicket = (client: QueryClient, ticket: Ticket) => {
  takeIntoLists(client, ticket);
  takeIntoRecord(client, ticket);
};

// A merge frame names the duplicate and the ticket it went into; both records change.
const bothMerged = {
  patch: (client: QueryClient, p: { ticket_id: string; into_id: string }) =>
    [p.ticket_id, p.into_id].forEach((id) => void client.invalidateQueries(recordQueries(getTicketKey, id))),
};

const afterDrag = createAfterBurst(burstQuietMs);
const readAfterDrag = {
  // A frame that names no project is read as every board's.
  patch: (client: QueryClient, p: { project_id?: string }) =>
    afterDrag(p.project_id ?? "", () => void client.invalidateQueries({ queryKey: [getTicketsByProjectKey, ...(p.project_id ? [p.project_id] : [])] })),
};

// The board moves the card and those that made room for it in place, unless its order can't be proved (ADR 0610).
const followDrag = {
  patch: (client: QueryClient, p: TicketMove, again: boolean) => {
    const listKey = [getTicketsByProjectKey, p.project_id];
    const key = client.getQueryData(listKey) ? listKey : openTicketsKey(listKey);
    const board = again ? undefined : client.getQueryData<Ticket[]>(key);
    const placed = board && moveTicketInList(board, p);
    if (!placed) return readAfterDrag.patch(client, p);
    client.setQueryData<Ticket[]>(key, placed);
  },
};

// A column that changes stage or goes adds tickets to the open ones or takes some away.
const readOpenTickets = {
  patch: (client: QueryClient, p: { status: { project_id: string } }) =>
    void client.invalidateQueries({ queryKey: openTicketsKey([getTicketsByProjectKey, p.status.project_id]), exact: true }),
};

const intoLists = { patch: (client: QueryClient, p: { ticket?: unknown }) => takeIntoLists(client, p.ticket as Partial<Ticket> | undefined) };
const intoRecord = { patch: (client: QueryClient, p: { ticket?: unknown }) => takeIntoRecord(client, p.ticket as Partial<Ticket> | undefined) };

// The board shows titles only, so its list leaves bodies out; a ticket's screen reads its own.
// ticket.assignee_changed is left out: it is published beside ticket.developer_changed, so following both refetched twice.
const ticketsByProjectQuery = defineQuery({
  key: getTicketsByProjectKey,
  fetch: (projectId: string | undefined) => api.get<Ticket[]>(`/api/tickets?project_id=${encodeURIComponent(projectId ?? "")}&without=body`),
  refreshes: {
    "ticket.created": { key: (p) => p.ticket.project_id },
    // A deleted lane's cards move to the uncategorized one, at its end.
    "category.deleted": { key: (p) => p.category.project_id },
    "status.updated": readOpenTickets,
    "status.deleted": readOpenTickets,
    "ticket.updated": intoLists,
    "ticket.status_changed": intoLists,
    "ticket.developer_changed": intoLists,
    "ticket.tester_changed": intoLists,
    "ticket.due_date_changed": intoLists,
    "ticket.finished": intoLists,
    "ticket.claimed": intoLists,
    "ticket.claim_released": intoLists,
    "ticket.claim_expired": intoLists,
    // The move also puts the card at the end of its new lane, which only the list knows.
    "ticket.category_changed": readAfterDrag,
    "ticket.labels_changed": intoLists,
    "ticket.position_changed": followDrag,
    // A merge closes the duplicate without a status frame, and an un-merge reopens it.
    "ticket.merged": { key: (p) => p.project_id },
    "ticket.unmerged": { key: (p) => p.project_id },
    "ticket.deleted": {
      patch: (client, p) => client.setQueriesData<Ticket[]>({ queryKey: [getTicketsByProjectKey] }, (list) => list?.filter((t) => t.id !== p.id)),
    },
    "ticket.project_changed": {
      patch: (client, p) => {
        void client.invalidateQueries({ queryKey: [getTicketsByProjectKey, p.project_id] });
        void client.invalidateQueries({ queryKey: [getTicketsByProjectKey, p.previous_project_id] });
      },
    },
  },
});

export const useFetchTicketsByProject = (projectId: string | undefined) =>
  useQuery({ ...ticketsByProjectQuery.options(projectId), enabled: !!projectId });

// Kept on the phone like the whole list, since a board whose done section stays folded never reads that one.
const openTicketsQuery = (projectId: string | undefined) => {
  const queryKey = openTicketsKey([getTicketsByProjectKey, projectId]);
  return queryOptions({
    queryKey,
    queryFn: async ({ client }) =>
      keepDoneOnScreen(
        await api.get<Ticket[]>(`/api/tickets?project_id=${encodeURIComponent(projectId ?? "")}&without=body&open=true`),
        client.getQueryData<Ticket[]>(queryKey),
        client.getQueryData<BoardStatus[]>([getProjectStatusesKey, projectId]),
      ),
    ...keptOptions(queryKey, (tickets: Ticket[]) => tickets, {}),
  });
};

const countDone = (client: QueryClient, projectId: string) => void client.invalidateQueries({ queryKey: [getTicketCountsKey, projectId] });

const ifDone = (client: QueryClient, projectId: string, ...statusIds: string[]) => {
  const columns = client.getQueryData<BoardStatus[]>([getProjectStatusesKey, projectId]);
  if (statusIds.some((status) => isDone({ id: "", status }, columns) ?? true)) countDone(client, projectId);
};

// How many tickets each column holds, asked for the done ones: the rest are on the board to be counted.
const ticketCountsQuery = defineQuery({
  key: getTicketCountsKey,
  fetch: async (projectId: string | undefined) => (await api.get<{ tickets_by_status: Record<string, number> }>(`/api/projects/${encodeURIComponent(projectId ?? "")}/ticket-counts`)).tickets_by_status,
  refreshes: {
    "ticket.created": { patch: (client, p) => ifDone(client, p.ticket.project_id, p.ticket.status) },
    "ticket.status_changed": { patch: (client, p) => ifDone(client, p.ticket.project_id, p.from, p.to) },
    "ticket.merged": { key: (p) => p.project_id },
    "ticket.unmerged": { key: (p) => p.project_id },
    "ticket.deleted": "all",
    "ticket.project_changed": { patch: (client, p) => [p.project_id, p.previous_project_id].forEach((id) => countDone(client, id)) },
    "status.updated": { key: (p) => p.status.project_id },
    "status.deleted": { key: (p) => p.status.project_id },
  },
});

// The whole list, four times the open one's size, is read once the done tickets are wanted, and stays from then on; doneIn is false until it is here (ADR 0611).
export const useFetchBoardTickets = (projectId: string | undefined, wantsDone: boolean) => {
  const client = useQueryClient();
  const counts = useQuery({ ...ticketCountsQuery.options(projectId), enabled: !!projectId });
  const [whole, setWhole] = useState(false);
  // Without a count, as for a viewer who may not read the project itself, only the tickets say how many are done.
  if (!whole && (wantsDone || counts.isError)) setWhole(true);
  // Under no project's key until it is wanted, so nothing reads the kept copy off the disk either.
  const list = ticketsByProjectQuery.options(whole ? projectId : undefined);
  const doneIn = whole && client.getQueryCache().build(client, client.defaultQueryOptions(list)).state.data !== undefined;
  const first = useQuery({ ...openTicketsQuery(projectId), enabled: !!projectId && !doneIn });
  const all = useQuery({ ...list, enabled: !!projectId && whole && (doneIn || first.isFetched) });
  // From here on only the whole list is followed, so the other must not stay behind as an older copy.
  useEffect(() => {
    if (doneIn) client.removeQueries({ queryKey: openTicketsKey([getTicketsByProjectKey, projectId]), exact: true });
  }, [client, doneIn, projectId]);
  const tickets = all.data ?? first.data;
  const error = whole ? all.error : first.error;
  return { tickets, doneIn: all.data !== undefined, counts: counts.data, error, isPending: !tickets && !error };
};

// id may be a key such as WEB-1, which is unique only within a workspace, so a key comes with the workspace's slug.
export const ticketQuery = defineQuery({
  key: getTicketKey,
  fetch: (id: string | undefined, workspace: string) =>
    api.get<Ticket>(`/api/tickets/${encodeURIComponent(id ?? "")}${workspace ? `?workspace=${encodeURIComponent(workspace)}` : ""}`),
  // A deleted ticket refetches into its not-found state; a moved one, under its new project.
  refreshes: {
    "ticket.updated": intoRecord,
    "ticket.status_changed": intoRecord,
    "ticket.developer_changed": intoRecord,
    "ticket.tester_changed": intoRecord,
    "ticket.due_date_changed": intoRecord,
    "ticket.finished": intoRecord,
    "ticket.claimed": intoRecord,
    "ticket.claim_released": intoRecord,
    "ticket.claim_expired": intoRecord,
    "ticket.category_changed": { record: (p) => p.ticket_id },
    // A drag moves updated_at, which the next tick sends as what it was made on.
    "ticket.position_changed": { record: (p) => p.ticket_id },
    "ticket.labels_changed": intoRecord,
    "ticket.merged": bothMerged,
    "ticket.unmerged": bothMerged,
    "ticket.deleted": { record: (p) => p.id },
    "ticket.project_changed": { record: (p) => p.ticket_id },
  },
});

// A ticket a board already holds is shown from there, all but its body, while its own read is out.
export const useFetchTicket = (id: string | undefined, workspace = "") => {
  const client = useQueryClient();
  return useQuery({
    ...ticketQuery.options(id, workspace),
    enabled: !!id,
    placeholderData: () =>
      client
        .getQueriesData<Ticket[]>({ queryKey: [getTicketsByProjectKey] })
        .flatMap(([, list]) => list ?? [])
        .find((t) => t.id === id),
  });
};

// A tick sends the whole body from the copy shown, with its updated_at, so a save made since is refused, not overwritten.
export const useTickTicketTask = () => {
  const client = useQueryClient();
  const showBody = (id: string, body: string) => client.setQueriesData<Ticket>(recordQueries(getTicketKey, id), (old) => old && { ...old, body });
  return useMutation({
    mutationFn: requires("tickets:write", ({ ticket, body }: { ticket: Ticket; body: string }) =>
      api.patch<Ticket>(`/api/tickets/${ticket.id}`, { title: ticket.title, body, expected_updated_at: ticket.updated_at }),
    ),
    onMutate: async ({ ticket, body }) => {
      const askAgain = await pauseReads(client, recordQueries(getTicketKey, ticket.id));
      showBody(ticket.id, body);
      return askAgain;
    },
    onError: (_, { ticket }) => {
      showBody(ticket.id, ticket.body);
      void client.invalidateQueries(recordQueries(getTicketKey, ticket.id));
    },
    onSuccess: (ticket) => takeTicket(client, ticket),
    onSettled: (_ticket, _error, _tick, askAgain) => askAgain?.(),
  });
};

// Gets or creates the ticket's chat thread; kept here (not ChatHooks) since it's a ticket-screen action, not a
// conversation-list concern — Chat only needs to render whatever conversation id this hands it.
export const useOpenTicketThread = () =>
  useMutation({
    mutationFn: requires("tickets:read", ({ id, workspaceId }: { id: string; workspaceId: string }) =>
      api.post<{ id: string }>(`/api/chat/tickets/${id}/thread`, { workspace_id: workspaceId })),
  });

// A report lands on the doc's open feedback ticket when it has one; a joined ticket is taken in place, and a new one comes with ticket.created.
export const useReportDoc = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:write", (input: { doc_id: string; text: string; quote: string }) =>
      api.post<{ ticket: Ticket; joined: boolean }>("/api/tickets/doc-feedback", input)),
    onSuccess: ({ ticket, joined }) => {
      if (joined) takeTicket(client, ticket);
    },
  });
};
