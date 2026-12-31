import { queryOptions, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";
import { toast } from "sonner";

import { TicketRole } from "@nexul/client-core/ticketPeople";
import { createAfterBurst, burstQuietMs } from "@nexul/client-core/afterBurst";
import { keepDoneOnScreen, openTicketsKey } from "@nexul/client-core/openTickets";
import { requires } from "@nexul/client-core/requires";
import type { OrderChange, TicketMove } from "@nexul/client-core/ticketOrder";
import { isTrailActive } from "@nexul/client-core/trail";

import { api, errorMessage } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import { ticketMoveRequest } from "@/api/ticketMoveRequest";
import {
  getTicketKey,
  getTicketsByDocKey,
  getTicketsByProjectKey,
  statusRemoved,
  ticketCategoryMoved,
  ticketChanged,
  ownTicketCreated,
  ownTicketRemoved,
  ticketCreated,
  ticketEdited,
  ticketFetched,
  ticketProjectMoved,
  ticketRemoved,
  ticketPlaced,
  ticketsReordered,
  ticketStagesMoved,
  type CategoryMove,
  type TicketEdit,
} from "@/hooks/TicketCache";
import { getTestTargetKey } from "@/hooks/TicketTestHooks";
import { getAllLabelsKey } from "@/hooks/LabelHooks";
import { getProjectStatusesKey } from "@/hooks/StatusHooks";
import { getTicketLinkSetKey } from "@/hooks/TicketLinkHooks";
import type { DocFeedbackFormData } from "@/models/Doc";
import type { BoardStatus } from "@/models/Status";
import type { BranchLink, LinkBranchFormData, LinkPRFormData, PRLink, SaveTicketFormData, Ticket, TicketLinks } from "@/models/Ticket";
import type { TicketPriority } from "@nexul/client-core/ticketPriority";
import { type RunFrame } from "@/models/Trail";
import { followEach, type LiveFollower } from "@/lib/live";

export const getTicketLinksKey = "getTicketLinks";
const getTicketIdByKeyKey = "getTicketIdByKey";

// Shared by the ticket page and the hover prefetch of whatever opens it.
export const ticketQuery = (id: string | undefined) =>
  queryOptions({
    queryKey: [getTicketKey, id],
    queryFn: async () => (await api.get<Ticket>(`/api/tickets/${id}`)).data,
    enabled: !!id,
  });

export const useFetchTicket = (id: string | undefined) => useQuery(ticketQuery(id));

// A PREFIX-NUMBER link reads its one ticket by key and seeds the ticket's own view, so the page reads it once.
export const ticketIdByKeyQuery = (key: string | undefined, workspaceId: string) =>
  queryOptions({
    queryKey: [getTicketIdByKeyKey, workspaceId, key],
    queryFn: async ({ client }) => {
      const ticket = (await api.get<Ticket>(`/api/tickets/${key}`, { params: { workspace: workspaceId } })).data;
      ticketFetched(client, ticket);
      return ticket.id;
    },
    enabled: !!key,
  });

export const useFetchTicketIdByKey = (key: string | undefined, workspaceId: string) => useQuery(ticketIdByKeyQuery(key, workspaceId));

export const useFetchTicketsByDoc = (docId: string | undefined) =>
  useQuery({
    queryKey: [getTicketsByDocKey, docId],
    queryFn: async () => (await api.get<Ticket[]>("/api/tickets", { params: { doc_id: docId } })).data,
    enabled: !!docId,
  });

// The board and pickers show titles only, so a project's list leaves bodies out; a ticket's page reads its own.
const ticketsByProjectQuery = (projectId: string | undefined) =>
  queryOptions({
    queryKey: [getTicketsByProjectKey, projectId],
    queryFn: async () => (await api.get<Ticket[]>("/api/tickets", { params: { project_id: projectId, without: "body" } })).data,
    enabled: !!projectId,
  });

export const useFetchTicketsByProject = (projectId: string | undefined) => useQuery(ticketsByProjectQuery(projectId));

// gcTime 0: nothing follows these tickets once no board shows them, so they never come back old.
const openTicketsQuery = (projectId: string | undefined) =>
  queryOptions({
    queryKey: openTicketsKey(ticketsByProjectQuery(projectId).queryKey),
    queryFn: async ({ client, queryKey }) =>
      keepDoneOnScreen(
        (await api.get<Ticket[]>("/api/tickets", { params: { project_id: projectId, without: "body", open: true } })).data,
        client.getQueryData<Ticket[]>(queryKey),
        client.getQueryData<BoardStatus[]>([getProjectStatusesKey, projectId]),
      ),
    gcTime: 0,
  });

// The board paints from the open tickets and reads the whole list after them; doneIn is false until that one is here.
export const useFetchBoardTickets = (projectId: string | undefined) => {
  const client = useQueryClient();
  const whole = ticketsByProjectQuery(projectId);
  const open = openTicketsQuery(projectId);
  const doneIn = client.getQueryData(whole.queryKey) !== undefined;
  const first = useQuery({ ...open, enabled: !!projectId && !doneIn });
  const all = useQuery({ ...whole, enabled: !!projectId && (doneIn || first.isFetched) });
  // From here on only the whole list is followed, so the other must not stay behind as an older copy.
  useEffect(() => {
    if (doneIn) client.removeQueries({ queryKey: openTicketsKey([getTicketsByProjectKey, projectId]), exact: true });
  }, [client, doneIn, projectId]);
  const tickets = all.data ?? first.data;
  return { tickets, doneIn: all.data !== undefined, error: all.error, isPending: !tickets && all.isPending };
};

export const useCreateTicket = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:write", async (input: SaveTicketFormData) => (await api.post<Ticket>("/api/tickets", input)).data),
    onSuccess: async (created, vars) => {
      await ownTicketCreated(client, created);
      if (vars.origin_id) await client.invalidateQueries({ queryKey: [getTicketLinkSetKey, vars.origin_id] });
      if (vars.parent_id) await client.invalidateQueries({ queryKey: [getTicketLinkSetKey, vars.parent_id] });
      toast.success("Ticket created");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// A report lands on the doc's open feedback ticket when it has one, so the toast says which happened.
export const useReportDoc = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:write", async (input: DocFeedbackFormData & { doc_id: string }) =>
      (await api.post<{ ticket: Ticket; joined: boolean }>("/api/tickets/doc-feedback", input)).data),
    onSuccess: async ({ ticket, joined }) => {
      await (joined ? ticketChanged(client, ticket.id) : ownTicketCreated(client, ticket));
      toast.success(joined ? "Added to the doc's open feedback ticket" : "Feedback ticket opened");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// Without a body the server quotes the message.
type MessageTicketInput = Pick<SaveTicketFormData, "project_id" | "title" | "type_id" | "category_id" | "developer" | "tester"> & {
  message_id: string;
  body?: string | undefined;
};

// A message files one ticket: asked again, the server answers the one it already has (joined).
export const useTicketFromMessage = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:write", async (input: MessageTicketInput) =>
      (await api.post<{ ticket: Ticket; joined: boolean }>("/api/tickets/from-message", input)).data),
    onSuccess: async ({ ticket, joined }) => {
      await (joined ? ticketChanged(client, ticket.id) : ownTicketCreated(client, ticket));
      toast.success(joined ? "This message already has a ticket" : "Ticket created");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useUpdateTicket = () => {
  const client = useQueryClient();
  return useMutation({
    // silent: the second half of a create (attaching its pasted files), which already said "Ticket created".
    mutationFn: requires("tickets:write", async ({ id, title, body }: { id: string; title: string; body: string; silent?: boolean }) =>
      (await api.patch<Ticket>(`/api/tickets/${id}`, { title, body })).data),
    onSuccess: async (updated, vars) => {
      await ticketChanged(client, updated);
      if (!vars.silent) toast.success("Ticket updated");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useDeleteTicket = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:delete", async (id: string) => {
      await api.delete(`/api/tickets/${id}`);
    }),
    // Not awaited: the page leaves first, so its refetch of the deleted ticket never shows a not-found screen.
    onSuccess: (_, id) => {
      void ownTicketRemoved(client, id);
      toast.success("Ticket deleted");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// A field edit shows in every view on the click; a refusal puts the old value back and offers to send it again.
// silent: one step of a board drop, which shows the move itself and takes the answers at the end (useBoardActions).
const useTicketEdit = <V extends { id: string; silent?: boolean }>(
  send: (vars: V) => Promise<Ticket>,
  fields: (vars: V, before: Ticket | undefined) => Partial<Ticket>,
  saved?: () => Promise<unknown>,
) => {
  const client = useQueryClient();
  const edit = useMutation({
    mutationFn: send,
    onMutate: async (vars): Promise<TicketEdit | undefined> =>
      vars.silent ? undefined : ticketEdited(client, vars.id, (before) => fields(vars, before)),
    onSuccess: async (ticket, vars, edited) => {
      if (vars.silent) return;
      await (edited ? edited.saved(ticket) : ticketChanged(client, ticket));
      await saved?.();
    },
    onError: (error, vars, edited) => {
      if (vars.silent) {
        toast.error(errorMessage(error));
        return;
      }
      edited?.undo();
      toast.error(errorMessage(error), { action: { label: "Retry", onClick: () => { edit.mutate(vars); } } });
    },
    onSettled: (_ticket, _error, _vars, edited) => edited?.askAgain(),
  });
  return edit;
};

export const useUpdateTicketStatus = () =>
  useTicketEdit(
    requires("tickets:write", async ({ id, status }: { id: string; status: string; silent?: boolean }) =>
      (await api.patch<Ticket>(`/api/tickets/${id}/status`, { status }, ticketMoveRequest)).data),
    ({ status }) => ({ status }),
  );

export const useSetTicketPerson = () =>
  useTicketEdit(
    requires("tickets:write", async ({ id, role, login }: { id: string; role: TicketRole; login: string }) =>
      (await api.patch<Ticket>(`/api/tickets/${id}/${role}`, { login })).data),
    // The id goes with the login, or the old person's id would keep matching until the server answers.
    ({ role, login }) => (role === TicketRole.Tester ? { tester: login, tester_id: "" } : { developer: login, developer_id: "" }),
  );

export const useSetTicketDueOn = () =>
  useTicketEdit(
    requires("tickets:write", async ({ id, dueOn }: { id: string; dueOn: string }) =>
      (await api.patch<Ticket>(`/api/tickets/${id}/due-date`, { due_on: dueOn })).data),
    ({ dueOn }) => ({ due_on: dueOn }),
  );

export const useSetTicketPriority = () =>
  useTicketEdit(
    requires("tickets:write", async ({ id, priority }: { id: string; priority: TicketPriority }) =>
      (await api.patch<Ticket>(`/api/tickets/${id}/priority`, { priority })).data),
    ({ priority }) => ({ priority }),
  );

// Frees the ticket from its claim, whoever holds it, so a stopped agent's ticket can be picked up again.
export const useReleaseTicketClaim = () =>
  useTicketEdit(
    requires("tickets:write", async ({ id }: { id: string }) => (await api.delete<Ticket>(`/api/tickets/${id}/claim`)).data),
    () => ({ claim: undefined }),
  );

export const useSetTicketSource = () =>
  useTicketEdit(
    requires("tickets:write", async ({ id, docId }: { id: string; docId: string }) =>
      (await api.patch<Ticket>(`/api/tickets/${id}/source`, { doc_id: docId })).data),
    ({ docId }) => ({ doc_id: docId }),
  );

export const useSetTicketType = () =>
  useTicketEdit(
    requires("tickets:write", async ({ id, typeId }: { id: string; typeId: string }) =>
      (await api.patch<Ticket>(`/api/tickets/${id}/type`, { type_id: typeId })).data),
    ({ typeId }) => ({ type_id: typeId }),
  );

const without = (ticket: Ticket | undefined, label: string) => (ticket?.labels ?? []).filter((l) => l !== label);

export const useAddLabel = () => {
  const client = useQueryClient();
  return useTicketEdit(
    requires("tickets:write", async ({ id, label }: { id: string; label: string }) =>
      (await api.post<Ticket>(`/api/tickets/${id}/labels`, { label })).data),
    ({ label }, before) => ({ labels: [...without(before, label), label] }),
    () => client.invalidateQueries({ queryKey: [getAllLabelsKey] }),
  );
};

export const useRemoveLabel = () =>
  useTicketEdit(
    requires("tickets:write", async ({ id, label }: { id: string; label: string }) =>
      (await api.delete<Ticket>(`/api/tickets/${id}/labels/${encodeURIComponent(label)}`)).data),
    ({ label }, before) => ({ labels: without(before, label) }),
  );

// Named by the cards around it, so somebody else's drag a moment earlier isn't undone. The card animating in is feedback enough for a toast.
// One step of a board drop, which takes the answer into the cache (useBoardActions).
export const useUpdateTicketPosition = () =>
  useMutation({
    mutationFn: requires("tickets:write", async ({ id, after, before }: { id: string; after?: string | undefined; before?: string | undefined }) =>
      (await api.patch<Ticket & { order?: OrderChange }>(`/api/tickets/${id}/position`, { after_id: after, before_id: before }, ticketMoveRequest)).data),
    onError: (error) => toast.error(errorMessage(error)),
  });

export const useFetchTicketLinks = (id: string | undefined) =>
  useQuery({
    queryKey: [getTicketLinksKey, id],
    queryFn: async () => (await api.get<TicketLinks>(`/api/tickets/${id}/links`)).data,
    enabled: !!id,
  });

export const useLinkBranch = () =>
  useChange({
    mutationFn: requires("tickets:write", async ({ id, input }: { id: string; input: LinkBranchFormData }) =>
      (await api.post<TicketLinks>(`/api/tickets/${id}/branches`, input)).data),
    refresh: (_, vars) => [[getTicketLinksKey, vars.id], [getTestTargetKey, vars.id]],
    done: "Branch linked",
  });

export const useLinkPR = () =>
  useChange({
    mutationFn: requires("tickets:write", async ({ id, input }: { id: string; input: LinkPRFormData }) =>
      (await api.post<TicketLinks>(`/api/tickets/${id}/prs`, input)).data),
    refresh: (_, vars) => [[getTicketLinksKey, vars.id]],
    done: "Pull request linked",
  });

// The server answers with the ticket's links as they stand, so they replace the cached ones without a refetch.
const useUnlinkMutation = <TInput extends { id: string }>(request: (input: TInput) => Promise<TicketLinks>, success: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: request,
    onSuccess: (links, vars) => {
      client.setQueryData([getTicketLinksKey, vars.id], links);
      toast.success(success);
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useUnlinkBranch = () =>
  useUnlinkMutation(
    requires("tickets:write", async ({ id, branch }: { id: string; branch: BranchLink }) =>
      (await api.delete<TicketLinks>(`/api/tickets/${id}/branches`, { params: { owner: branch.owner, repo: branch.repo, branch: branch.branch } })).data),
    "Branch unlinked",
  );

export const useUnlinkPR = () =>
  useUnlinkMutation(
    requires("tickets:write", async ({ id, pr }: { id: string; pr: PRLink }) =>
      (await api.delete<TicketLinks>(`/api/tickets/${id}/prs`, { params: { owner: pr.owner, repo: pr.repo, number: pr.number } })).data),
    "Pull request unlinked",
  );

// Ticket frames carry the whole ticket after the change (internal/tickets/events.go).
interface TicketPayload {
  ticket: Ticket;
}

type StatusFrame = { status: { id: string; project_id: string; kind: string }; previous_kind?: string };

const changedTopics = [
  "ticket.updated", "ticket.developer_changed", "ticket.tester_changed", "ticket.due_date_changed",
  "ticket.claimed", "ticket.claim_released", "ticket.claim_expired", "ticket.labels_changed", "ticket.field_changed",
];

const afterDrag = createAfterBurst(burstQuietMs);

export const ticketFollower: LiveFollower = {
  "ticket.created": ({ ticket }: TicketPayload, { client }) => ticketCreated(client, ticket),
  ...followEach(changedTopics, ({ ticket }: TicketPayload, { client }) => ticketChanged(client, ticket)),
  ...followEach(["ticket.status_changed", "ticket.finished"], ({ ticket }: TicketPayload, { client }) => ticketChanged(client, ticket, undefined, true)),
  "ticket.project_changed": ({ ticket_id, project_id, previous_project_id }: { ticket_id: string; project_id: string; previous_project_id: string }, { client }) =>
    ticketProjectMoved(client, ticket_id, project_id, previous_project_id),
  "ticket.category_changed": (move: CategoryMove, { client, again }) => ticketCategoryMoved(client, move, again),
  // A drag that can't be followed in place, or whose frame is followed again, reads the board once when the frames stop.
  "ticket.position_changed": (move: TicketMove, { client, again }) => {
    if (again || !ticketPlaced(client, move)) afterDrag(move.project_id, () => void ticketsReordered(client, move.project_id));
  },
  "ticket.deleted": ({ id }: { id: string }, { client }) => ticketRemoved(client, id),
  // A deleted lane's cards move to the uncategorized one, at its end.
  "category.deleted": ({ category }: { category: { project_id: string } }, { client }) => ticketsReordered(client, category.project_id),
  // The rows on the viewer sort by column, so a new order of columns reorders them.
  "status.reordered": ({ project_id }: { project_id: string }, { client }) => ticketStagesMoved(client, project_id),
  // A column changing stage or going may add, drop or reorder the project's tickets on the viewer.
  "status.updated": ({ status, previous_kind }: StatusFrame, { client }) => previous_kind !== status.kind && ticketStagesMoved(client, status.project_id),
  "status.deleted": ({ status }: StatusFrame, { client }) => Promise.all([statusRemoved(client, status.id), ticketStagesMoved(client, status.project_id)]),
  // A copy that came up or was torn down changes where an open ticket is previewed and tested.
  "deploy.updated": ({ status }: { status: string }, { client }) => status === "healthy" && client.invalidateQueries({ queryKey: [getTestTargetKey] }),
  "service.deleted": (_payload: unknown, { client }) => client.invalidateQueries({ queryKey: [getTestTargetKey] }),
  // A pull request or branch was linked or unlinked, or a linked pull request closed or merged.
  "ticket.evidence_changed": ({ ticket_id, cause }: { ticket_id: string; cause: string }, { client }) =>
    cause === "link" &&
    Promise.all([getTicketLinksKey, getTestTargetKey].map((key) => client.invalidateQueries({ queryKey: [key, ticket_id], exact: true }))),
  // A finished run has moved its ticket to its new column and may have linked a branch or pull request.
  "play.run": (run: RunFrame, { client }) =>
    run.target_type === "ticket" &&
    !isTrailActive(run.state) &&
    Promise.all([ticketChanged(client, run.target_id), client.invalidateQueries({ queryKey: [getTicketLinksKey, run.target_id], exact: true })]),
};
