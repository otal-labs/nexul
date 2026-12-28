import type { QueryClient, QueryKey } from "@tanstack/react-query";

import type { LinkedTicket, SubProgressByTicket } from "@nexul/client-core/ticketLinks";
import { isDone, isOpenTicketsKey, openTicketsKey } from "@nexul/client-core/openTickets";
import { pauseReads } from "@nexul/client-core/pausedReads";
import { isOlderCopy, keepPlace, movedCopy, moveTicketInList, withShownFields, type TicketMove } from "@nexul/client-core/ticketOrder";

import { byStage, isOnYou } from "@/components/home/homeTickets";
import { getMeKey } from "@/hooks/AuthHooks";
import { getProjectStatusesKey } from "@/hooks/StatusHooks";
import { getBlockersKey, getSubProgressKey, getTicketLinkSetKey, linkedTickets } from "@/hooks/TicketLinkHooks";
import type { BoardStatus } from "@/models/Status";
import type { Ticket, TicketRow, TicketRowPage } from "@/models/Ticket";
import type { MeResponse } from "@/models/User";
import type { BlockersByTicket, TicketLinkSet } from "@/models/TicketLink";

export const getTicketKey = "getTicket";
export const getTicketsByDocKey = "getTicketsByDoc";
export const getTicketsByProjectKey = "getTicketsByProject";
// The home's short lists of rows: [key, projectId] for the tickets on the viewer, [key, projectId, ids] for those named.
export const getTicketsOnYouKey = "getTicketsOnYou";
export const getTicketRowsKey = "getTicketRows";

// The two list views and which tickets each holds; the key's second element is the doc or project it filters on.
const listViews: { key: string; holds: (ticket: Ticket, param: unknown) => boolean }[] = [
  { key: getTicketsByDocKey, holds: (ticket, docId) => ticket.doc_id === docId },
  { key: getTicketsByProjectKey, holds: (ticket, projectId) => ticket.project_id === projectId },
];

const cachedLists = (client: QueryClient) =>
  listViews.flatMap((view) => client.getQueriesData<Ticket[]>({ queryKey: [view.key] }).map(([key, list]) => ({ view, key, list })));

const cachedTicket = (client: QueryClient, id: string): Ticket | undefined =>
  client.getQueryData<Ticket>([getTicketKey, id]) ??
  cachedLists(client)
    .flatMap(({ list }) => list ?? [])
    .find((t) => t.id === id);

// A list of the open tickets keeps a card that moves to a done column, but isn't read for one it doesn't hold.
const lacks = (client: QueryClient, key: QueryKey, ticket: Ticket) =>
  !isOpenTicketsKey(key) || !isDone(ticket, client.getQueryData<BoardStatus[]>([getProjectStatusesKey, ticket.project_id]));

const refetch = (client: QueryClient, queryKey: QueryKey) => client.invalidateQueries({ queryKey, exact: true });

// Whether a view's own copy of the ticket shows another title, column or merge than ticket has; a bare id counts as different.
const differs = (shown: LinkedTicket, ticket: Ticket | undefined) =>
  !ticket || shown.title !== ticket.title || shown.status !== ticket.status || !!shown.finished !== !!ticket.finished_at;

// Other tickets' link sets, the board's blockers and sub-ticket counts show a ticket's title, stage and whether it merged.
// Each is judged by its own copy, since the board may have read the change before they did. A ticket that starts
// blocking, and the counts, which name parents alone, can't be judged so: they refetch when the stage may have moved.
const refetchMentions = (client: QueryClient, id: string, ticket: Ticket | undefined, stageMayMove: boolean) => {
  const behind = (shown: LinkedTicket[]) => shown.some((t) => t.id === id && differs(t, ticket));
  const sets = client
    .getQueriesData<TicketLinkSet>({ queryKey: [getTicketLinkSetKey] })
    .filter(([, set]) => set && behind(linkedTickets(set)))
    .map(([key]) => refetch(client, key));
  const blockers = client.getQueryData<BlockersByTicket>([getBlockersKey]);
  const parents = Object.keys(client.getQueryData<SubProgressByTicket>([getSubProgressKey]) ?? {}).length > 0;
  return [
    ...sets,
    ...(stageMayMove || (blockers && behind(Object.values(blockers).flat())) ? [refetch(client, [getBlockersKey])] : []),
    ...(stageMayMove && parents ? [refetch(client, [getSubProgressKey])] : []),
  ];
};

// The viewer's edits still being saved, by ticket: the fields each shows, and the server's newest copy as frames bring it.
interface PendingEdit {
  fields: Partial<Ticket>;
  server: Ticket | undefined;
  // A frame that came meanwhile needs a read, which would undo what the edit shows until it is answered.
  readAfter?: boolean;
}

// Keyed by the cache, which a follower's client shares with the hooks' own.
const pendingEdits = new WeakMap<object, Map<string, PendingEdit[]>>();

const pendingOn = (client: QueryClient, id: string): PendingEdit[] => pendingEdits.get(client.getQueryCache())?.get(id) ?? [];

const setPending = (client: QueryClient, id: string, edits: PendingEdit[]) => {
  const byTicket = pendingEdits.get(client.getQueryCache()) ?? new Map<string, PendingEdit[]>();
  pendingEdits.set(client.getQueryCache(), byTicket);
  if (edits.length > 0) byTicket.set(id, edits);
  if (edits.length === 0) byTicket.delete(id);
};

const pendingFields = (client: QueryClient, id: string): Partial<Ticket> => Object.assign({}, ...pendingOn(client, id).map(({ fields }) => fields)) as Partial<Ticket>;

const settle = async (work: Promise<unknown>[]) => {
  await Promise.all(work);
};

// A bare id, from an endpoint that returns no ticket, refetches the views holding it instead of patching them.
// previous is the copy the change is measured against; an edit passes the one from before it showed. stageMoved says the
// column or the merge changed whatever previous shows: a fresher read, or the frame's own first follow, may have it already.
export const ticketChanged = (
  client: QueryClient,
  changed: Ticket | string,
  previous = cachedTicket(client, typeof changed === "string" ? changed : changed.id),
  stageMoved = false,
): Promise<void> => {
  if (typeof changed === "string") {
    const holders = cachedLists(client).filter(({ list }) => list?.some((t) => t.id === changed));
    const rows = rowViewsHolding(client, changed).map((key) => refetch(client, key));
    return settle([refetch(client, [getTicketKey, changed]), ...holders.map(({ key }) => refetch(client, key)), ...rows, ...refetchMentions(client, changed, undefined, false)]);
  }
  // Either a frame or a save's answer can be the older of the two, and the views can be of different ages: ask each.
  const isNewer = (held: Ticket | undefined) => !!held && isOlderCopy(changed, held);
  const held = cachedTicket(client, changed.id);
  if (isNewer(held)) return settle(refetchMentions(client, changed.id, held, stageMoved));
  for (const edit of pendingOn(client, changed.id)) edit.server = changed;
  // What the viewer just set stays on screen until the server answers it.
  const ticket = withShownFields(changed, pendingFields(client, changed.id));
  client.setQueryData<Ticket>([getTicketKey, ticket.id], (old) => old && keepPlace(ticket, old));
  const work = rowViewsChanged(client, ticket);
  for (const { view, key, list } of cachedLists(client)) {
    if (!list || isNewer(list.find((t) => t.id === ticket.id))) continue;
    const belongs = view.holds(ticket, key[1]);
    const present = list.some((t) => t.id === ticket.id);
    if (present && belongs) client.setQueryData<Ticket[]>(key, list.map((t) => (t.id === ticket.id ? keepPlace(ticket, t) : t)));
    if (present && !belongs) client.setQueryData<Ticket[]>(key, list.filter((t) => t.id !== ticket.id));
    if (!present && belongs && lacks(client, key, ticket)) work.push(refetch(client, key));
  }
  const moved = stageMoved || previous?.status !== changed.status || previous?.finished_at !== changed.finished_at;
  work.push(...refetchMentions(client, changed.id, changed, moved));
  return settle(work);
};

const asRow = ({ id, project_id, number, title, status, updated_at }: TicketRow): TicketRow => ({ id, project_id, number, title, status, updated_at });

const onYouPages = (client: QueryClient) => client.getQueriesData<TicketRowPage>({ queryKey: [getTicketsOnYouKey] });

const namedRows = (client: QueryClient) => client.getQueriesData<TicketRow[]>({ queryKey: [getTicketRowsKey] });

// A row on the viewer takes the change in place while it stays on them in the same order; joining, leaving or moving
// refetches for the server's rows and count. Without the viewer or the columns cached, any row it may touch refetches.
const onYouChanged = (client: QueryClient, key: QueryKey, page: TicketRowPage, ticket: Ticket): Promise<unknown> | undefined => {
  const projectId = key[1] as string;
  const present = page.items.some((t) => t.id === ticket.id);
  if (!present && ticket.project_id !== projectId) return undefined;
  const statuses = client.getQueryData<BoardStatus[]>([getProjectStatusesKey, projectId]);
  const me = client.getQueryData<MeResponse>([getMeKey])?.user;
  if (!statuses || !me) return refetch(client, key);
  const belongs = ticket.project_id === projectId && isOnYou(ticket, statuses, me);
  if (!present && !belongs) return undefined;
  const items = page.items.map((t) => (t.id === ticket.id ? asRow(ticket) : t));
  const kept = present && belongs && [...items].sort(byStage(statuses)).every((t, i) => t === items[i]);
  if (!kept) return refetch(client, key);
  client.setQueryData<TicketRowPage>(key, { ...page, items });
  return undefined;
};

const rowViewsChanged = (client: QueryClient, ticket: Ticket): Promise<unknown>[] => {
  for (const [key, rows] of namedRows(client)) {
    if (rows?.some((t) => t.id === ticket.id)) client.setQueryData<TicketRow[]>(key, rows.map((t) => (t.id === ticket.id ? asRow(ticket) : t)));
  }
  return onYouPages(client).flatMap(([key, page]) => (page ? [onYouChanged(client, key, page, ticket)] : [])).filter((work) => work !== undefined);
};

const rowViewsHolding = (client: QueryClient, id: string): QueryKey[] => [
  ...onYouPages(client).filter(([, page]) => page?.items.some((t) => t.id === id)).map(([key]) => key),
  ...namedRows(client).filter(([, rows]) => rows?.some((t) => t.id === id)).map(([key]) => key),
];

// A column's stage moved or the column went, so the rows on the viewer and a board's open tickets may gain or lose some.
export const ticketStagesMoved = (client: QueryClient, projectId: string) =>
  settle([refetch(client, [getTicketsOnYouKey, projectId]), refetch(client, openTicketsKey([getTicketsByProjectKey, projectId]))]);

const patchViews = (client: QueryClient, id: string, fields: Partial<Ticket>) => {
  client.setQueryData<Ticket>([getTicketKey, id], (old) => old && withShownFields(old, fields));
  for (const { key, list } of cachedLists(client)) {
    if (list?.some((t) => t.id === id)) client.setQueryData<Ticket[]>(key, list.map((t) => (t.id === id ? withShownFields(t, fields) : t)));
  }
};

export interface TicketEdit {
  // Shows the server's answer, or the newer copy a frame brought while it was out.
  saved: (answer: Ticket) => Promise<void>;
  undo: () => void;
  // Asks again for the reads the edit cancelled, once it has settled.
  askAgain: () => void;
}

const pick = (ticket: Ticket | undefined, fields: Partial<Ticket>) =>
  Object.fromEntries(Object.keys(fields).map((field) => [field, ticket?.[field as keyof Ticket]])) as Partial<Ticket>;

// Times are whole seconds, so a copy that holds the edit counts as written at or after it, whatever its time.
const newest = (answer: Ticket, { fields, server }: PendingEdit, before: Ticket | undefined) => {
  if (!server || server === before) return answer;
  const holdsEdit = JSON.stringify(pick(server, fields)) === JSON.stringify(pick(answer, fields));
  return holdsEdit || isOlderCopy(answer, server) ? server : answer;
};

// An edit shows in every view holding the ticket before the server answers. undo puts back what the server holds now, not
// what it held before the edit, and asks for the ticket again.
export const ticketEdited = async (client: QueryClient, id: string, edit: (before: Ticket | undefined) => Partial<Ticket>): Promise<TicketEdit> => {
  const holders = cachedLists(client).filter(({ list }) => list?.some((t) => t.id === id));
  // The whole list may be on its way behind the open tickets, from before the edit.
  const wholes = holders.filter(({ key }) => isOpenTicketsKey(key)).map(({ key }) => key.slice(0, 2));
  const askAgain = await pauseReads(client, ...[[getTicketKey, id], ...holders.map(({ key }) => key), ...wholes].map((queryKey) => ({ queryKey, exact: true })));
  const before = cachedTicket(client, id);
  const pending: PendingEdit = { fields: edit(before), server: before };
  setPending(client, id, [...pendingOn(client, id), pending]);
  patchViews(client, id, pending.fields);
  const settled = () => setPending(client, id, pendingOn(client, id).filter((other) => other !== pending));
  return {
    saved: async (answer) => {
      settled();
      await ticketChanged(client, newest(answer, pending, before), before);
      if (!pending.readAfter) return;
      const others = pendingOn(client, id);
      for (const other of others) other.readAfter = true;
      if (others.length === 0) await ticketChanged(client, id);
    },
    undo: () => {
      settled();
      patchViews(client, id, { ...pick(pending.server, pending.fields), ...pendingFields(client, id) });
      void ticketChanged(client, id);
    },
    askAgain,
  };
};

// What ticket.category_changed carries; a server older than the place leaves its three fields out.
export interface CategoryMove extends Partial<Pick<Ticket, "position" | "revision" | "updated_at">> {
  ticket_id: string;
  category_id: string;
}

// A category move puts the ticket where the server did, in each view by that view's own copy: one from right before the
// move takes it, one that has it already stays, and one that missed a change before it is read.
export const ticketCategoryMoved = (client: QueryClient, move: CategoryMove, again: boolean): Promise<void> => {
  const { ticket_id: id, category_id, position, revision, updated_at } = move;
  if (again || position === undefined || revision === undefined || updated_at === undefined) return ticketChanged(client, id);
  const pageKey = [getTicketKey, id];
  const lists = cachedLists(client).map(({ key, list }) => ({ key, held: list?.find((t) => t.id === id) }));
  const views = [{ key: pageKey, held: client.getQueryData<Ticket>(pageKey) }, ...lists];
  if (views.every(({ held }) => !held)) return ticketChanged(client, id);
  return settle(
    views.flatMap(({ key, held }) => {
      const at = held?.revision ?? -1;
      if (!held || at >= revision) return [];
      const saving = pendingOn(client, id);
      if (held.revision === undefined && saving.length > 0) {
        for (const edit of saving) edit.readAfter = true;
        return [];
      }
      if (at !== revision - 1) return [refetch(client, key)];
      const moved = { ...held, category_id, position, revision, updated_at };
      client.setQueryData<Ticket | Ticket[]>(key, (old) => (Array.isArray(old) ? old.map((t) => (t.id === id ? moved : t)) : moved));
      return rowViewsChanged(client, moved);
    }),
  );
};

// A move changes the key the ticket shows under and the boards that hold it, so the project it left, the one it joined,
// every other list holding it and its link views refetch for the server's copy.
export const ticketProjectMoved = (client: QueryClient, id: string, projectId: string, previousProjectId: string): Promise<void> => {
  const holders = cachedLists(client).filter(({ list }) => list?.some((t) => t.id === id)).map(({ key }) => key);
  const onYou = [projectId, previousProjectId].map((project) => [getTicketsOnYouKey, project]);
  const boards = [projectId, previousProjectId].map((project) => [getTicketsByProjectKey, project]).flatMap((key) => [key, openTicketsKey(key)]);
  const keys = [[getTicketKey, id], ...boards, ...onYou, ...holders, ...rowViewsHolding(client, id)];
  const unique = new Map(keys.map((key) => [JSON.stringify(key), key]));
  return settle([...[...unique.values()].map((key) => refetch(client, key)), ...refetchMentions(client, id, undefined, false)]);
};

// A ticket read another way (by its key) becomes its own view, so the page that opens it by id reads nothing again.
export const ticketFetched = (client: QueryClient, ticket: Ticket) => client.setQueryData<Ticket>([getTicketKey, ticket.id], ticket);

// A new ticket: the lists that hold it refetch for the server's order, and its own view starts from the server's copy.
export const ticketCreated = (client: QueryClient, ticket: Ticket): Promise<void> => {
  client.setQueryData<Ticket>([getTicketKey, ticket.id], ticket);
  return settle([...cachedLists(client).filter(({ view, key }) => view.holds(ticket, key[1])).map(({ key }) => refetch(client, key)), ...rowViewsChanged(client, ticket)]);
};

// For the viewer's own new ticket: a board list asked for before it would take it away again, so that one starts over.
export const ownTicketCreated = async (client: QueryClient, ticket: Ticket): Promise<void> => {
  await pauseReads(client, { queryKey: [getTicketsByProjectKey, ticket.project_id] });
  await ticketCreated(client, ticket);
};

// For the viewer's own delete, which such a list would undo.
export const ownTicketRemoved = async (client: QueryClient, id: string): Promise<void> => {
  const askAgain = await pauseReads(client, { queryKey: [getTicketsByProjectKey] });
  const removed = ticketRemoved(client, id);
  askAgain();
  await removed;
};

// A card put at a place by hand moves in every view of it, and the cards that made room move with it. False when the
// project's board isn't cached or can't be proved to follow the move, so it has to be read.
export const ticketPlaced = (client: QueryClient, move: TicketMove): boolean => {
  const wholeKey = [getTicketsByProjectKey, move.project_id];
  const boardKey = client.getQueryData(wholeKey) ? wholeKey : openTicketsKey(wholeKey);
  const board = client.getQueryData<Ticket[]>(boardKey);
  const placed = board && moveTicketInList(board, move);
  if (!placed) return false;
  client.setQueryData<Ticket[]>(boardKey, placed);
  rowViewsChanged(client, placed.find((t) => t.id === move.ticket_id) as Ticket);
  const places = new Map(placed.map((t) => [t.id, t.position]));
  const follow = (held: Ticket) => (held.id === move.ticket_id ? movedCopy(held, move) : { ...held, position: places.get(held.id) ?? held.position });
  for (const { key, list } of cachedLists(client)) {
    if (key[0] === getTicketsByProjectKey || !list?.some((t) => places.has(t.id))) continue;
    const followed = list.map(follow);
    if (followed.some((t) => !t)) void refetch(client, key);
    if (followed.every((t) => !!t)) client.setQueryData<Ticket[]>(key, followed);
  }
  for (const [key, page] of client.getQueriesData<Ticket>({ queryKey: [getTicketKey] })) {
    if (!page || !places.has(page.id)) continue;
    const followed = follow(page);
    if (!followed) void refetch(client, key);
    if (followed) client.setQueryData<Ticket>(key, followed);
  }
  return true;
};

// Cards of the project changed places by hand, so its board, and every list or page holding one of its tickets, rereads.
export const ticketsReordered = (client: QueryClient, projectId: string): Promise<void> => {
  const lists = cachedLists(client).filter(({ key, list }) => key[1] === projectId || list?.some((t) => t.project_id === projectId));
  const pages = client.getQueriesData<Ticket>({ queryKey: [getTicketKey] }).filter(([, ticket]) => ticket?.project_id === projectId);
  return settle([...lists.map(({ key }) => refetch(client, key)), ...pages.map(([key]) => refetch(client, key))]);
};

// A deleted ticket leaves every list, and an open page of it refetches into its not-found state.
export const ticketRemoved = (client: QueryClient, id: string): Promise<void> => {
  for (const { key, list } of cachedLists(client)) {
    if (list?.some((t) => t.id === id)) client.setQueryData<Ticket[]>(key, list.filter((t) => t.id !== id));
  }
  for (const [key, rows] of namedRows(client)) {
    if (rows?.some((t) => t.id === id)) client.setQueryData<TicketRow[]>(key, rows.filter((t) => t.id !== id));
  }
  const onYou = onYouPages(client).filter(([, page]) => page?.items.some((t) => t.id === id)).map(([key]) => refetch(client, key));
  return settle([refetch(client, [getTicketKey, id]), ...onYou, ...refetchMentions(client, id, undefined, true)]);
};

// A deleted column's tickets move to another one server-side, so every view holding one of them refetches.
export const statusRemoved = (client: QueryClient, statusId: string): Promise<void> => {
  const lists = cachedLists(client);
  const singles = client.getQueriesData<Ticket>({ queryKey: [getTicketKey] }).flatMap(([, t]) => (t ? [t] : []));
  const moved = new Set([...lists.flatMap(({ list }) => list ?? []), ...singles].filter((t) => t.status === statusId).map((t) => t.id));
  const holders = lists.filter(({ list }) => list?.some((t) => moved.has(t.id)));
  return settle([...holders.map(({ key }) => refetch(client, key)), ...[...moved].map((id) => refetch(client, [getTicketKey, id]))]);
};
