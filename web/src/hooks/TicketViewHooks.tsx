import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import type { LiveFollower } from "@/lib/live";
import type { TicketView, TicketViewFilter } from "@nexul/client-core/ticketViews";

export const getTicketViewsKey = "getTicketViews";

export const useFetchTicketViews = (projectId: string | undefined) =>
  useQuery({
    queryKey: [getTicketViewsKey, projectId],
    queryFn: async () => (await api.get<TicketView[]>("/api/ticket-views", { params: { project_id: projectId } })).data,
    enabled: !!projectId,
  });

interface CreateTicketView {
  project_id: string;
  name: string;
  shared: boolean;
  filter: TicketViewFilter;
}

export const useCreateTicketView = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:read", async (view: CreateTicketView) => (await api.post<TicketView>("/api/ticket-views", view)).data),
    onSuccess: async (view) => {
      await client.invalidateQueries({ queryKey: [getTicketViewsKey, view.project_id] });
      toast.success(`Saved view "${view.name}"`);
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

interface UpdateTicketView {
  id: string;
  name?: string;
  shared?: boolean;
  filter?: TicketViewFilter;
}

export const useUpdateTicketView = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async ({ id, ...patch }: UpdateTicketView) => (await api.patch<TicketView>(`/api/ticket-views/${id}`, patch)).data),
    onSuccess: (view) => client.invalidateQueries({ queryKey: [getTicketViewsKey, view.project_id] }),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useDeleteTicketView = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async (view: TicketView) => api.delete(`/api/ticket-views/${view.id}`)),
    onSuccess: async (_, view) => {
      await client.invalidateQueries({ queryKey: [getTicketViewsKey, view.project_id] });
      toast.success(`Deleted view "${view.name}"`);
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const ticketViewFollower: LiveFollower = {
  "ticket_view.changed": ({ project_id }: { project_id: string }, { client }) =>
    client.invalidateQueries({ queryKey: [getTicketViewsKey, project_id], exact: true }),
};
