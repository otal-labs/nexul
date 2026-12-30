import { useMutation, useMutationState, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { pauseReads } from "@nexul/client-core/pausedReads";
import { requires } from "@nexul/client-core/requires";
import { withShownFields } from "@nexul/client-core/ticketOrder";
import type { TicketRole } from "@nexul/client-core/ticketPeople";
import type { TicketPriority } from "@nexul/client-core/ticketPriority";

import { api } from "@/api/client";
import { getTicketKey, getTicketsByProjectKey, takeTicket } from "@/hooks/TicketHooks";
import { recordQueries } from "@/lib/queryClient";
import type { Ticket } from "@/models/Ticket";

const changeTicketKey = "changeTicket";

// A pick shows at once wherever the ticket does, so its sheet closes on the tap; a refusal puts the old value back and reads again.
const shownOnTicket = <Input extends { id: string }>(client: QueryClient, fieldsOf: (input: Input) => Partial<Ticket>) => {
  const show = (id: string, change: (ticket: Ticket) => Ticket) => {
    client.setQueriesData<Ticket[]>({ queryKey: [getTicketsByProjectKey] }, (list) => (list?.some((t) => t.id === id) ? list.map((t) => (t.id === id ? change(t) : t)) : list));
    client.setQueriesData<Ticket>(recordQueries(getTicketKey, id), (held) => held && change(held));
  };
  return {
    mutationKey: [changeTicketKey],
    // One after the other: two moves made offline would otherwise leave at once, and the older could land last.
    scope: { id: changeTicketKey },
    onMutate: async (input: Input) => {
      const askAgain = await pauseReads(client, { queryKey: [getTicketsByProjectKey] }, recordQueries(getTicketKey, input.id));
      const fields = fieldsOf(input);
      const held = [
        ...client.getQueriesData<Ticket>(recordQueries(getTicketKey, input.id)).map(([, record]) => record),
        ...client.getQueriesData<Ticket[]>({ queryKey: [getTicketsByProjectKey] }).map(([, list]) => list?.find((t) => t.id === input.id)),
      ].find((copy) => !!copy);
      show(input.id, (ticket) => withShownFields(ticket, fields));
      const undo = () => {
        if (held) show(input.id, (ticket) => ({ ...ticket, ...Object.fromEntries([...Object.keys(fields), "revision"].map((field) => [field, held[field as keyof Ticket]])) }));
      };
      return { askAgain, undo };
    },
    onError: (_error: Error, { id }: Input, shown: { undo: () => void } | undefined) => {
      shown?.undo();
      void client.invalidateQueries({ queryKey: [getTicketsByProjectKey] });
      void client.invalidateQueries(recordQueries(getTicketKey, id));
    },
    onSuccess: (ticket: Ticket) => takeTicket(client, ticket),
    onSettled: (_ticket: unknown, _error: Error | null, _input: Input, shown: { askAgain: () => void } | undefined) => shown?.askAgain(),
  };
};

// Why the newest change to the ticket was refused, for the screen under the sheet that asked for it and closed.
export const useTicketRefusal = (id: string | undefined): Error | null => {
  const [since] = useState(Date.now);
  const changes = useMutationState({
    filters: {
      mutationKey: [changeTicketKey],
      predicate: ({ state }) => state.submittedAt >= since && (state.variables as { id: string } | undefined)?.id === id,
    },
    select: ({ state }) => state.error as Error | null,
  });
  return changes.at(-1) ?? null;
};

// A change answers in milliseconds; one still open after this is stuck, so it fails, the ticket goes back and the changes behind it leave.
const ticketChangeTimeoutMs = 15_000;

export const useUpdateTicketStatus = () =>
  useMutation({
    ...shownOnTicket<{ id: string; status: string }>(useQueryClient(), ({ status }) => ({ status })),
    mutationFn: requires("tickets:write", ({ id, status }: { id: string; status: string }) =>
      api.patch<Ticket>(`/api/tickets/${id}/status`, { status }, ticketChangeTimeoutMs)),
  });

export const useSetTicketPerson = () =>
  useMutation({
    // The id is the server's to name; until then the login finds the person.
    ...shownOnTicket<{ id: string; role: TicketRole; login: string }>(useQueryClient(), ({ role, login }) => ({ [role]: login, [`${role}_id`]: undefined })),
    mutationFn: requires("tickets:write", ({ id, role, login }: { id: string; role: TicketRole; login: string }) =>
      api.patch<Ticket>(`/api/tickets/${id}/${role}`, { login }, ticketChangeTimeoutMs)),
  });

export const useSetTicketPriority = () =>
  useMutation({
    ...shownOnTicket<{ id: string; priority: TicketPriority }>(useQueryClient(), ({ priority }) => ({ priority })),
    mutationFn: requires("tickets:write", ({ id, priority }: { id: string; priority: TicketPriority }) =>
      api.patch<Ticket>(`/api/tickets/${id}/priority`, { priority }, ticketChangeTimeoutMs)),
  });

// Frees the ticket from its claim, whoever holds it, so a stopped agent's ticket can be picked up again.
export const useReleaseTicketClaim = () =>
  useMutation({
    ...shownOnTicket<{ id: string }>(useQueryClient(), () => ({ claim: undefined })),
    mutationFn: requires("tickets:write", ({ id }: { id: string }) => api.delete<Ticket>(`/api/tickets/${id}/claim`, ticketChangeTimeoutMs)),
  });
