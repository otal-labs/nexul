import { useQuery } from "@tanstack/react-query";

import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import type { LiveFollower } from "@/lib/live";
import type { Ticket } from "@/models/Ticket";
import type { TicketField, TicketFieldKind, TicketFieldValue } from "@/models/TicketField";

export const getTicketFieldsKey = "getTicketFields";
export const getTicketFieldValuesKey = "getTicketFieldValues";

// Every field of the project, the removed ones too, which settings offers to restore.
export const useFetchProjectTicketFields = (projectId: string | undefined) =>
  useQuery({
    queryKey: [getTicketFieldsKey, projectId],
    queryFn: async () => (await api.get<TicketField[]>("/api/ticket-fields", { params: { project_id: projectId, removed: true } })).data,
    enabled: !!projectId,
  });

export const useFetchTicketFieldValues = (ticketId: string, enabled: boolean) =>
  useQuery({
    queryKey: [getTicketFieldValuesKey, ticketId],
    queryFn: async () => (await api.get<TicketFieldValue[]>(`/api/tickets/${ticketId}/fields`)).data,
    enabled,
  });

// The fields a ticket's page shows with the value each holds, "" for none; a project without any reads no values.
export const useTicketFieldsShown = (ticket: Pick<Ticket, "id" | "project_id">) => {
  const fields = useFetchProjectTicketFields(ticket.project_id);
  const shown = fields.data?.filter((field) => !field.removed) ?? [];
  const values = useFetchTicketFieldValues(ticket.id, shown.length > 0);
  return {
    error: fields.error ?? values.error,
    isPending: fields.isPending || (shown.length > 0 && values.isPending),
    fields: values.data ? shown.map((field) => ({ field, value: values.data.find((v) => v.field_id === field.id)?.value ?? "" })) : [],
  };
};

interface CreateTicketField {
  project_id: string;
  name: string;
  kind: TicketFieldKind;
  options: string[];
}

export const useCreateTicketField = () =>
  useChange({
    mutationFn: requires("projects:write", async (input: CreateTicketField) => (await api.post<TicketField>("/api/ticket-fields", input)).data),
    refresh: (field) => [[getTicketFieldsKey, field.project_id]],
    done: "Field added",
  });

interface UpdateTicketField {
  id: string;
  name?: string;
  options?: string[];
  removed?: boolean;
}

// A renamed, removed or restored field changes what every ticket of the project shows, so the open values are read again.
export const useUpdateTicketField = () =>
  useChange({
    mutationFn: requires("projects:write", async ({ id, ...patch }: UpdateTicketField) => (await api.patch<TicketField>(`/api/ticket-fields/${id}`, patch)).data),
    refresh: (field) => [[getTicketFieldsKey, field.project_id], [getTicketFieldValuesKey]],
    done: "Field updated",
  });

interface SetTicketFieldValue {
  ticketId: string;
  fieldId: string;
  value: string;
}

// No toast: the row itself shows the new value.
export const useSetTicketFieldValue = () =>
  useChange({
    mutationFn: requires("tickets:write", async ({ ticketId, fieldId, value }: SetTicketFieldValue) =>
      (await api.patch<Ticket>(`/api/tickets/${ticketId}/fields`, { field: fieldId, value })).data),
    refresh: (_, { ticketId }) => [[getTicketFieldValuesKey, ticketId]],
  });

export const ticketFieldFollower: LiveFollower = {
  "ticket_field.changed": ({ project_id }: { project_id: string }, { client }) =>
    Promise.all([
      client.invalidateQueries({ queryKey: [getTicketFieldsKey, project_id], exact: true }),
      client.invalidateQueries({ queryKey: [getTicketFieldValuesKey] }),
    ]),
  "ticket.field_changed": ({ ticket }: { ticket: { id: string } }, { client }) =>
    client.invalidateQueries({ queryKey: [getTicketFieldValuesKey, ticket.id], exact: true }),
  "ticket.project_changed": ({ ticket_id }: { ticket_id: string }, { client }) =>
    client.invalidateQueries({ queryKey: [getTicketFieldValuesKey, ticket_id], exact: true }),
};
