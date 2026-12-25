import { useMutation, useQuery, useQueryClient, type QueryClient, type QueryKey } from "@tanstack/react-query";
import { useNavigate, useParams } from "react-router";
import { toast } from "sonner";

import { burstQuietMs, createAfterBurst } from "@nexul/client-core/afterBurst";
import { SubjectType } from "@nexul/client-core/notifications";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { notViewing } from "@/stores/viewAsStore";
import type { DocFolder } from "@/models/DocFolder";
import type { Notification, UnreadCount } from "@/models/Notification";
import { groupInbox, inboxRows, type InboxRow } from "@/utils/InboxUtility";
import { followEach, refetchHolding, type LiveFollower } from "@/lib/live";

export const getNotificationsKey = "getNotifications";
export const getUnreadCountKey = "getUnreadCount";

// The inbox and its badge follow the selected workspace, like every other workspace-scoped page; the list comes grouped.
export const useFetchInbox = () => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  return useQuery({
    queryKey: [getNotificationsKey, workspaceId],
    queryFn: async () =>
      (await api.get<Notification[]>("/api/notifications", { params: { workspace_id: workspaceId } })).data,
    select: groupInbox,
  });
};

export const inboxRowPath = (key: string) => `/inbox/${key}`;

// The row the path names, while it is still listed.
export const useSelectedInboxRow = (): InboxRow | undefined => {
  const { data } = useFetchInbox();
  const { rowKey } = useParams();
  return data && rowKey ? inboxRows(data).find((r) => r.key === rowKey) : undefined;
};

// Opening a row puts it in the path and marks every unread notification in it read.
export const useOpenInboxRow = () => {
  const navigate = useNavigate();
  const wsPath = useWorkspacePath();
  const markRead = useMarkNotificationsRead();
  return (row: InboxRow) => {
    navigate(wsPath(inboxRowPath(row.key)));
    if (row.unreadIds.length > 0) markRead.mutate(row.unreadIds);
  };
};

export const useFetchUnreadCount = (enabled = true) => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  return useQuery({
    queryKey: [getUnreadCountKey, workspaceId],
    queryFn: async () =>
      (await api.get<UnreadCount>("/api/notifications/unread-count", { params: { workspace_id: workspaceId } }))
        .data,
    enabled: enabled && !!workspaceId && notViewing(),
  });
};

// Every workspace's unread count at once, for the switcher; shares the badge's key prefix so the same invalidations reach it.
export const useFetchUnreadByWorkspace = () =>
  useQuery({
    queryKey: [getUnreadCountKey],
    queryFn: async () => (await api.get<UnreadCount>("/api/notifications/unread-count")).data,
    select: (d) => d.workspaces,
    enabled: notViewing,
  });

const refreshInbox = async (client: QueryClient) => {
  await client.invalidateQueries({ queryKey: [getNotificationsKey] });
  await client.invalidateQueries({ queryKey: [getUnreadCountKey] });
};

// Every cached inbox and count, so a refused mark puts each back as it was.
const inboxSnapshot = (client: QueryClient) => [
  ...client.getQueriesData<Notification[]>({ queryKey: [getNotificationsKey] }),
  ...client.getQueriesData<UnreadCount>({ queryKey: [getUnreadCountKey] }),
];

// The rows turn read and the badges drop on the click; the server's counts replace them once every mark lands.
const showRead = async (client: QueryClient, ids: string[]) => {
  await Promise.all([getNotificationsKey, getUnreadCountKey].map((key) => client.cancelQueries({ queryKey: [key] })));
  const snapshot = inboxSnapshot(client);
  const marked = new Map(
    client.getQueriesData<Notification[]>({ queryKey: [getNotificationsKey] })
      .flatMap(([, rows]) => rows ?? [])
      .filter((n) => !n.read && ids.includes(n.id))
      .map((n) => [n.id, n.workspace_id]),
  );
  client.setQueriesData<Notification[]>({ queryKey: [getNotificationsKey] }, (rows) => rows?.map((n) => (marked.has(n.id) ? { ...n, read: true } : n)));
  client.setQueriesData<UnreadCount>({ queryKey: [getUnreadCountKey] }, (unread) => {
    if (!unread) return unread;
    const workspaces = { ...unread.workspaces };
    let count = unread.count;
    for (const workspaceId of marked.values()) {
      if (!workspaces[workspaceId]) continue;
      workspaces[workspaceId] -= 1;
      count -= 1;
      if (workspaces[workspaceId] === 0) delete workspaces[workspaceId];
    }
    return { count, workspaces };
  });
  return snapshot;
};

export const useMarkNotificationsRead = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (ids: string[]) => Promise.all(ids.map(requires("none", (id) => api.post(`/api/notifications/${id}/read`)))),
    onMutate: (ids) => showRead(client, ids),
    onError: (error, _, snapshot) => {
      for (const [key, data] of snapshot ?? []) client.setQueryData(key, data);
      toast.error(errorMessage(error));
    },
    onSettled: () => refreshInbox(client),
  });
};

export const useMarkNotificationUnread = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async (id: string) => api.post(`/api/notifications/${id}/unread`)),
    onSuccess: () => refreshInbox(client),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useMarkAllNotificationsRead = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async () =>
      api.post("/api/notifications/read-all", undefined, {
        params: { workspace_id: useWorkspaceStore.getState().selectedWorkspaceId },
      })),
    onSuccess: async () => {
      await refreshInbox(client);
      toast.success("All notifications marked read");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

const refetchInboxes = (client: QueryClient, holds: (row: Notification) => boolean) =>
  refetchHolding(client, [getNotificationsKey], (rows: Notification[]) => rows.some(holds));

interface FolderPayload {
  folder: DocFolder;
}

// notification.created reaches only its recipients and names the workspace whose inbox holds the new notices.
interface NotificationCreatedPayload {
  workspace_id: string;
}

// The inbox and badge of that workspace, and the views across every workspace, which hold it too.
const showsWorkspace = (workspaceId: string) => ({ queryKey }: { queryKey: QueryKey }) => !queryKey[1] || queryKey[1] === workspaceId;

const afterReads = createAfterBurst(burstQuietMs);

// The inbox groups doc rows by the folder each doc is in now, so a move, rename, or delete regroups them.
export const notificationFollower: LiveFollower = {
  "notification.created": ({ workspace_id }: NotificationCreatedPayload, { client }) =>
    Promise.all([getNotificationsKey, getUnreadCountKey].map((key) => client.invalidateQueries({ queryKey: [key], predicate: showsWorkspace(workspace_id) }))),
  // Marking several at once sends a frame each, so the inbox and its count are read once when they stop.
  "notification.read_changed": (_payload: unknown, { client }) => afterReads("inbox", () => void refreshInbox(client)),
  // The inbox leaves out what is gone, and shows a doc taken out of the trash again.
  ...followEach(["doc.trashed", "doc.restored", "service.deleted", "ticket.deleted", "memory.deleted"], (_payload: unknown, { client }) =>
    afterReads("inbox", () => void refreshInbox(client))),
  // It also leaves out what its reader may not read; a rule for a role names nobody, so each holder reads again.
  "access.grant.changed": ({ resource_type }: { resource_type: string }, { client }) =>
    ["doc", "folder", "stack", "project"].includes(resource_type) && refreshInbox(client),
  "doc.moved": ({ doc }: { doc: { id: string } }, { client }) => refetchInboxes(client, (n) => n.subject_type === SubjectType.Doc && n.subject_id === doc.id),
  // Without a name the folder moved out of this person's sight.
  "doc.folder.updated": ({ folder }: FolderPayload, { client }) =>
    folder.name === undefined
      ? refetchInboxes(client, (n) => n.folder_id === folder.id)
      : client.setQueriesData<Notification[]>({ queryKey: [getNotificationsKey] }, (rows) =>
      rows?.some((n) => n.folder_id === folder.id) ? rows.map((n) => (n.folder_id === folder.id ? { ...n, folder_name: folder.name, folder_is_default: folder.is_default } : n)) : rows,
    ),
  "doc.folder.deleted": ({ folder }: FolderPayload, { client }) => refetchInboxes(client, (n) => n.folder_id === folder.id),
};
