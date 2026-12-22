import { queryOptions, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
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

export const useCreateTicketType = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("projects:write", async ({ project_id, name }: { project_id: string; name: string }) =>
      (await api.post<TicketType>("/api/ticket-types", { project_id, name })).data),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: [getTicketTypesKey] });
      await client.invalidateQueries({ queryKey: [getProjectTicketTypesKey] });
      toast.success("Ticket type created");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// Full-replacement PATCH: an omitted field clears server-side, so callers resend the other's current value.
export const useRenameTicketType = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("projects:write", async ({ id, name, color }: { id: string; name: string; color: string }) =>
      (await api.patch<TicketType>(`/api/ticket-types/${id}`, { name, color })).data),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: [getTicketTypesKey] });
      await client.invalidateQueries({ queryKey: [getProjectTicketTypesKey] });
      toast.success("Ticket type updated");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useSetTicketTypeTemplate = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("projects:write", async ({ id, body_template }: { id: string; body_template: string }) =>
      (await api.put<TicketType>(`/api/ticket-types/${id}/template`, { body_template })).data),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: [getTicketTypesKey] });
      await client.invalidateQueries({ queryKey: [getProjectTicketTypesKey] });
      toast.success("Template saved");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useSetTicketTypeDoneChecklist = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("projects:write", async ({ id, lines }: { id: string; lines: string[] }) =>
      (await api.put<TicketType>(`/api/ticket-types/${id}/done-checklist`, { lines })).data),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: [getTicketTypesKey] });
      await client.invalidateQueries({ queryKey: [getProjectTicketTypesKey] });
      toast.success("Definition of done saved");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useDeleteTicketType = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("projects:delete", async (id: string) => api.delete(`/api/ticket-types/${id}`)),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: [getTicketTypesKey] });
      await client.invalidateQueries({ queryKey: [getProjectTicketTypesKey] });
      toast.success("Ticket type removed");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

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
