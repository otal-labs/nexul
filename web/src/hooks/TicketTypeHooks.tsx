import { queryOptions, useQuery } from "@tanstack/react-query";

import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import type { TicketType } from "@/models/TicketType";
import { dropRow, replaceRow, type LiveFollower } from "@/lib/live";

export const getTicketTypesKey = "getTicketTypes";
export const getProjectTicketTypesKey = "getProjectTicketTypes";

export const projectTicketTypesQuery = (projectId: string | undefined) =>
  queryOptions({
    queryKey: [getProjectTicketTypesKey, projectId],
    queryFn: async () =>
      (await api.get<TicketType[]>("/api/ticket-types", { params: { project_id: projectId } })).data,
    enabled: !!projectId,
  });

export const useFetchProjectTicketTypes = (projectId: string | undefined) => useQuery(projectTicketTypesQuery(projectId));

export const useCreateTicketType = () =>
  useChange({
    mutationFn: requires("projects:write", async ({ project_id, name }: { project_id: string; name: string }) =>
      (await api.post<TicketType>("/api/ticket-types", { project_id, name })).data),
    refresh: [[getTicketTypesKey], [getProjectTicketTypesKey]],
    done: "Ticket type created",
  });

// Full-replacement PATCH: an omitted field clears server-side, so callers resend the other's current value.
export const useRenameTicketType = () =>
  useChange({
    mutationFn: requires("projects:write", async ({ id, name, color }: { id: string; name: string; color: string }) =>
      (await api.patch<TicketType>(`/api/ticket-types/${id}`, { name, color })).data),
    refresh: [[getTicketTypesKey], [getProjectTicketTypesKey]],
    done: "Ticket type updated",
  });

export const useSetTicketTypeTemplate = () =>
  useChange({
    mutationFn: requires("projects:write", async ({ id, body_template }: { id: string; body_template: string }) =>
      (await api.put<TicketType>(`/api/ticket-types/${id}/template`, { body_template })).data),
    refresh: [[getTicketTypesKey], [getProjectTicketTypesKey]],
    done: "Template saved",
  });

export const useSetTicketTypeDoneChecklist = () =>
  useChange({
    mutationFn: requires("projects:write", async ({ id, lines }: { id: string; lines: string[] }) =>
      (await api.put<TicketType>(`/api/ticket-types/${id}/done-checklist`, { lines })).data),
    refresh: [[getTicketTypesKey], [getProjectTicketTypesKey]],
    done: "Definition of done saved",
  });

export const useDeleteTicketType = () =>
  useChange({
    mutationFn: requires("projects:delete", async (id: string) => api.delete(`/api/ticket-types/${id}`)),
    refresh: [[getTicketTypesKey], [getProjectTicketTypesKey]],
    done: "Ticket type removed",
  });

interface TicketTypePayload {
  ticket_type: TicketType & { project_id: string };
}

export const ticketTypeFollower: LiveFollower = {
  "ticket_type.created": ({ ticket_type: type }: TicketTypePayload, { client }) =>
    client.invalidateQueries({ queryKey: [getProjectTicketTypesKey, type.project_id], exact: true }),
  "ticket_type.reordered": ({ project_id }: { project_id: string }, { client }) =>
    client.invalidateQueries({ queryKey: [getProjectTicketTypesKey, project_id], exact: true }),
  "ticket_type.updated": ({ ticket_type: type }: TicketTypePayload, { client }) => replaceRow(client, [getProjectTicketTypesKey, type.project_id], type),
  "ticket_type.deleted": ({ ticket_type: type }: TicketTypePayload, { client }) => dropRow(client, [getProjectTicketTypesKey, type.project_id], type.id),
};
