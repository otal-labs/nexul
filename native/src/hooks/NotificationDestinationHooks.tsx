import type { DestinationDelivery, NotificationDestination } from "@nexul/client-core/notificationDestinations";
import { hasPermission } from "@nexul/client-core/permissions";
import { requires } from "@nexul/client-core/requires";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { api } from "@/api/client";
import { useCurrentWorkspaceId, useFetchMyRole } from "@/hooks/WorkspaceHooks";
import { defineQuery } from "@/lib/liveQuery";

export const getDestinationsKey = "getNotificationDestinations";
export const getDeliveriesKey = "getDestinationDeliveries";

// A send, a switch and an edit on the web each publish the destination's frame, so its row's last send follows.
const destinationsQuery = defineQuery({
  key: getDestinationsKey,
  fetch: (workspaceId: string | undefined) => api.get<NotificationDestination[]>(`/api/workspaces/${workspaceId}/notification-destinations`),
  refreshes: { "notification.destination_changed": { key: (p) => p.workspace_id } },
});

// A destination opened from another workspace's notice reads that workspace's list.
export const useFetchDestinations = (inWorkspace?: string) => {
  const selected = useCurrentWorkspaceId();
  const workspaceId = inWorkspace || selected;
  return useQuery({ ...destinationsQuery.options(workspaceId), enabled: !!workspaceId });
};

// The last 50, newest first, as the web's dialog lists them.
const deliveriesQuery = defineQuery({
  key: getDeliveriesKey,
  fetch: (destinationId: string) => api.get<DestinationDelivery[]>(`/api/notification-destinations/${destinationId}/deliveries`),
  refreshes: { "notification.destination_changed": { record: (p) => p.id } },
});

export const useFetchDeliveries = (destinationId: string) => useQuery({ ...deliveriesQuery.options(destinationId), enabled: !!destinationId });

// The menu lists them for whoever may read the workspace's destinations; a deep link for anyone else gets the server's 403.
export const useShowDestinationsRow = (): boolean => hasPermission(useFetchMyRole().data?.permissions, "destinations:read");

// Pending until the list rereads, so a switch showing the value it sent never flicks back to the old one.
export const useSwitchDestination = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("destinations:write", ({ id, enabled }: { id: string; enabled: boolean }) =>
      api.patch<NotificationDestination>(`/api/notification-destinations/${id}`, { enabled }),
    ),
    onSuccess: () => client.invalidateQueries({ queryKey: [getDestinationsKey] }),
  });
};

// A refused send is the test's own answer, not a failed request: the screen says which.
export const useTestDestination = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("destinations:write", (id: string) => api.post<DestinationDelivery>(`/api/notification-destinations/${id}/test`)),
    onSuccess: () => Promise.all([client.invalidateQueries({ queryKey: [getDestinationsKey] }), client.invalidateQueries({ queryKey: [getDeliveriesKey] })]),
  });
};
