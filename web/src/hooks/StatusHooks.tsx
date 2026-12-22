import { queryOptions, useQueries, useQuery } from "@tanstack/react-query";

import { StatusKind } from "@nexul/client-core/boardStage";
import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import { stageMoved } from "@/hooks/TicketLinkHooks";
import type { BoardStatus } from "@/models/Status";
import { TicketStatus, type Ticket } from "@/models/Ticket";
import { dropRow, replaceRow, type LiveFollower } from "@/lib/live";

export const getStatusesKey = "getStatuses";
export const getProjectStatusesKey = "getProjectStatuses";

export const projectStatusesQuery = (projectId: string | undefined) =>
  queryOptions({
    queryKey: [getProjectStatusesKey, projectId],
    queryFn: async () =>
      (await api.get<BoardStatus[]>("/api/statuses", { params: { project_id: projectId } })).data,
    enabled: !!projectId,
  });

export const useFetchProjectStatuses = (projectId: string | undefined) => useQuery(projectStatusesQuery(projectId));

// Tickets filed before statuses became per-project columns can still hold one of these values.
const legacyStatuses: Record<string, Pick<BoardStatus, "name" | "kind" | "icon">> = {
  [TicketStatus.Open]: { name: "Open", kind: StatusKind.Backlog, icon: "" },
  [TicketStatus.InProgress]: { name: "In progress", kind: StatusKind.Progress, icon: "" },
  [TicketStatus.Done]: { name: "Done", kind: StatusKind.Done, icon: "" },
  [TicketStatus.Closed]: { name: "Closed", kind: StatusKind.Backlog, icon: "CircleX" },
};

export const resolveStatus = (statuses: BoardStatus[] | undefined, id: string) => statuses?.find((s) => s.id === id) ?? legacyStatuses[id];

export const useTicketStatus = (ticket: Pick<Ticket, "project_id" | "status">) => {
  const { data: statuses, isPending } = useFetchProjectStatuses(ticket.project_id);
  return { status: resolveStatus(statuses, ticket.status), isPending };
};

// How many of the tickets sit in a done-stage column, each read against its own project's columns.
export const useDoneCount = (tickets: Pick<Ticket, "project_id" | "status">[]) => {
  const projectIds = [...new Set(tickets.map((t) => t.project_id))];
  const columns = useQueries({ queries: projectIds.map((id) => projectStatusesQuery(id)) });
  return tickets.filter((t) => resolveStatus(columns[projectIds.indexOf(t.project_id)]?.data, t.status)?.kind === StatusKind.Done).length;
};

export const useCreateStatus = () =>
  useChange({
    mutationFn: requires("projects:write", async ({
      project_id,
      name,
      kind,
      icon,
    }: {
      project_id: string;
      name: string;
      kind: StatusKind;
      icon: string;
    }) => (await api.post<BoardStatus>("/api/statuses", { project_id, name, kind, icon })).data),
    refresh: [[getStatusesKey], [getProjectStatusesKey]],
    done: "Status column added",
  });

export const useRenameStatus = () =>
  useChange({
    mutationFn: requires("projects:write", async ({
      id,
      name,
      kind,
      icon,
    }: {
      id: string;
      name: string;
      kind: StatusKind;
      icon: string;
    }) => (await api.patch<BoardStatus>(`/api/statuses/${id}`, { name, kind, icon })).data),
    refresh: [[getStatusesKey], [getProjectStatusesKey]],
    done: "Status column updated",
  });

export const useReorderStatuses = () =>
  useChange({
    mutationFn: requires("projects:write", async ({ project_id, ids }: { project_id: string; ids: string[] }) =>
      api.post("/api/statuses/reorder", { project_id, ids })),
    refresh: [[getStatusesKey], [getProjectStatusesKey]],
    done: "Status order updated",
  });

export const useDeleteStatus = () =>
  useChange({
    mutationFn: requires("projects:delete", async (id: string) => api.delete(`/api/statuses/${id}`)),
    refresh: [[getStatusesKey], [getProjectStatusesKey]],
    done: "Status column removed",
  });

interface StatusPayload {
  status: BoardStatus & { project_id: string };
  // Set on status.updated: the column's stage before the change.
  previous_kind?: BoardStatus["kind"];
}

// Columns sort by stage, then position, so a row keeps its place only while both hold.
const sameOrder = (a: BoardStatus, b: BoardStatus) => a.kind === b.kind && a.position === b.position;

export const statusFollower: LiveFollower = {
  "status.created": ({ status }: StatusPayload, { client }) =>
    client.invalidateQueries({ queryKey: [getProjectStatusesKey, status.project_id], exact: true }),
  // The frame names the column's stage before the change, so the link views refetch only when done-ness may have moved.
  "status.updated": ({ status, previous_kind }: StatusPayload, { client }) => {
    void replaceRow(client, [getProjectStatusesKey, status.project_id], status, sameOrder);
    if (previous_kind === status.kind) return;
    return stageMoved(client, status.id);
  },
  "status.reordered": ({ project_id }: { project_id: string }, { client }) =>
    client.invalidateQueries({ queryKey: [getProjectStatusesKey, project_id], exact: true }),
  "status.deleted": ({ status }: StatusPayload, { client }) => {
    dropRow(client, [getProjectStatusesKey, status.project_id], status.id);
    return stageMoved(client, status.id);
  },
};
