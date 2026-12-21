import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { testOutcome, type DestinationDelivery, type NotificationDestination } from "@nexul/client-core/notificationDestinations";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import type { LiveFollower } from "@/lib/live";
import type { DestinationInput, DestinationPatch } from "@/models/NotificationDestination";
import { useWorkspaceStore } from "@/stores/workspaceStore";

export const getDestinationsKey = "notificationDestinations";
const getDeliveriesKey = "notificationDeliveries";

export const useFetchDestinations = (enabled = true) => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  return useQuery({
    queryKey: [getDestinationsKey, workspaceId],
    queryFn: async () => (await api.get<NotificationDestination[]>(`/api/workspaces/${workspaceId}/notification-destinations`)).data,
    enabled: enabled && workspaceId !== "",
    meta: { workspaceId },
  });
};

export const useFetchDeliveries = (destinationId: string) =>
  useQuery({
    queryKey: [getDeliveriesKey, destinationId],
    queryFn: async () => (await api.get<DestinationDelivery[]>(`/api/notification-destinations/${destinationId}/deliveries`)).data,
  });

// The answer keeps new_secret for the caller to show once; the list refetches without it.
export const useCreateDestination = () => {
  const client = useQueryClient();
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  return useMutation({
    mutationFn: requires("destinations:write", async (input: DestinationInput) =>
      (await api.post<NotificationDestination>(`/api/workspaces/${workspaceId}/notification-destinations`, input)).data,
    ),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: [getDestinationsKey] });
      toast.success("Destination added");
    },
  });
};

export const useUpdateDestination = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("destinations:write", async ({ id, patch }: { id: string; patch: DestinationPatch }) =>
      (await api.patch<NotificationDestination>(`/api/notification-destinations/${id}`, patch)).data,
    ),
    onSuccess: () => client.invalidateQueries({ queryKey: [getDestinationsKey] }),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useDeleteDestination = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("destinations:write", async (id: string) => api.delete(`/api/notification-destinations/${id}`)),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: [getDestinationsKey] });
      toast.success("Destination deleted");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// A refused send is the delivery's own result, shown as the toast, not a failed request.
export const useTestDestination = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("destinations:write", async (id: string) =>
      (await api.post<DestinationDelivery>(`/api/notification-destinations/${id}/test`)).data,
    ),
    onSuccess: async (sent) => {
      await client.invalidateQueries({ queryKey: [getDestinationsKey] });
      if (sent.status === "sent") {
        toast.success(testOutcome(sent));
        return;
      }
      toast.error(testOutcome(sent));
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const notificationDestinationFollower: LiveFollower = {
  "notification.destination_changed": (_payload: unknown, { client }) =>
    Promise.all([client.invalidateQueries({ queryKey: [getDestinationsKey] }), client.invalidateQueries({ queryKey: [getDeliveriesKey] })]),
};
