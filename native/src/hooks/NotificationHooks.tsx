import { replaceEqualDeep, useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useCallback } from "react";

import { burstQuietMs, createAfterBurst } from "@nexul/client-core/afterBurst";
import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { defineQuery } from "@/lib/liveQuery";
import { shownAtOnce } from "@/lib/shownAtOnce";
import { noticesAbout, type Notification, type UnreadCount } from "@/models/Notification";
import { useWorkspaceStore } from "@/stores/workspaceStore";

export const getNotificationsKey = "getNotifications";
export const getUnreadCountKey = "getUnreadCount";

const inWorkspace = (path: string, workspaceId: string | undefined) =>
  `${path}?workspace_id=${encodeURIComponent(workspaceId ?? "")}`;

const afterReads = createAfterBurst(burstQuietMs);

// Marking or deleting several at once sends a frame each, so each list is read once when they stop.
const readElsewhere = (key: string) => ({ patch: (client: QueryClient) => afterReads(key, () => void client.invalidateQueries({ queryKey: [key] })) });

// What is gone leaves the inbox and its count, and a doc taken out of the trash comes back to them.
const subjectGone = (key: string) => ({
  "doc.trashed": readElsewhere(key),
  "doc.restored": readElsewhere(key),
  "service.deleted": readElsewhere(key),
  "ticket.deleted": readElsewhere(key),
  "memory.deleted": readElsewhere(key),
});

const notificationsQuery = defineQuery({
  key: getNotificationsKey,
  fetch: (workspaceId: string | undefined) => api.get<Notification[]>(inWorkspace("/api/notifications", workspaceId)),
  refreshes: { "notification.created": "all", "notification.read_changed": readElsewhere(getNotificationsKey), ...subjectGone(getNotificationsKey) },
});

const unreadCountQuery = defineQuery({
  key: getUnreadCountKey,
  fetch: (workspaceId: string | undefined) => api.get<UnreadCount>(inWorkspace("/api/notifications/unread-count", workspaceId)),
  refreshes: { "notification.created": "all", "notification.read_changed": readElsewhere(getUnreadCountKey), ...subjectGone(getUnreadCountKey) },
});

// By default an item is compared with the one that stood in its place, so a new notice on top would make every other one new.
const sameById = (before: unknown, now: unknown) => {
  const old = (before ?? []) as Notification[];
  const held = new Map(old.map((notice) => [notice.id, notice]));
  const shared = (now as Notification[]).map((notice) => replaceEqualDeep(held.get(notice.id), notice));
  return shared.length === old.length && shared.every((notice, i) => notice === old[i]) ? before : shared;
};

// The Inbox and its tab badge follow the selected workspace, like every other tab.
export const useFetchNotifications = () => {
  const workspaceId = useCurrentWorkspaceId();
  return useQuery({ ...notificationsQuery.options(workspaceId), enabled: !!workspaceId, structuralSharing: sameById });
};

export const useFetchUnreadCount = (enabled = true) => {
  const workspaceId = useCurrentWorkspaceId();
  return useQuery({ ...unreadCountQuery.options(workspaceId), enabled: enabled && !!workspaceId });
};

// The Inbox caches one list per workspace and a push can come from any of them; the unscoped list holds them all.
export const findNotification = async (client: QueryClient, notificationId: string): Promise<Notification | undefined> => {
  const cached = client
    .getQueriesData<Notification[]>({ queryKey: [getNotificationsKey] })
    .flatMap(([, list]) => list ?? [])
    .find((n) => n.id === notificationId);
  if (cached) return cached;
  const notifications = await api.get<Notification[]>("/api/notifications");
  return notifications.find((n) => n.id === notificationId);
};

// One of the viewer's own notices by id, so a screen shows its text from the server, never from a link; null when it isn't theirs.
export const useNotification = (notificationId: string | undefined) => {
  const client = useQueryClient();
  return useQuery({
    queryKey: ["notificationById", notificationId],
    queryFn: async () => (await findNotification(client, notificationId ?? "")) ?? null,
    enabled: !!notificationId,
  });
};

const refreshNotifications = async (client: QueryClient) => {
  await client.invalidateQueries({ queryKey: [getNotificationsKey] });
  await client.invalidateQueries({ queryKey: [getUnreadCountKey] });
};

export const useMarkNotificationRead = () => {
  const client = useQueryClient();
  const workspaceId = useCurrentWorkspaceId();
  return useMutation({
    ...shownAtOnce<Notification[], string>(client, [getNotificationsKey, workspaceId], (list, id) => list.map((n) => (n.id === id ? { ...n, read: true } : n))),
    mutationFn: requires("none", (id: string) => api.post(`/api/notifications/${id}/read`)),
    onSuccess: () => refreshNotifications(client),
  });
};

// Reads every notice about the subject, looked up on the press: a function that closed over the list would change with each notice and render every row again.
export const useMarkSubjectRead = () => {
  const client = useQueryClient();
  const workspaceId = useCurrentWorkspaceId();
  const { mutate } = useMarkNotificationRead();
  return useCallback(
    (notice: Notification) => {
      for (const about of noticesAbout(client.getQueryData(notificationsQuery.options(workspaceId).queryKey) ?? [], notice)) if (!about.read) mutate(about.id);
    },
    [client, workspaceId, mutate],
  );
};

export const useMarkNotificationUnread = () => {
  const client = useQueryClient();
  const workspaceId = useCurrentWorkspaceId();
  return useMutation({
    ...shownAtOnce<Notification[], string>(client, [getNotificationsKey, workspaceId], (list, id) => list.map((n) => (n.id === id ? { ...n, read: false } : n))),
    mutationFn: requires("none", (id: string) => api.post(`/api/notifications/${id}/unread`)),
    onSuccess: () => refreshNotifications(client),
  });
};

export const useMarkAllNotificationsRead = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", () =>
      api.post(`/api/notifications/read-all?workspace_id=${encodeURIComponent(useWorkspaceStore.getState().selectedWorkspaceId ?? "")}`)),
    onSuccess: () => refreshNotifications(client),
  });
};
