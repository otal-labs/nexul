import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { toast } from "sonner";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import {
  useFetchInbox,
  useMarkAllNotificationsRead,
  useMarkNotificationsRead,
  notificationFollower,
} from "@/hooks/NotificationHooks";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import type { Notification } from "@/models/Notification";
import { followFrame, isStale, seeded } from "@/test/followFrame";
import { burstQuietMs } from "@nexul/client-core/afterBurst";

vi.mock("@/api/client", () => ({
  api: {
    get: vi.fn(),
    post: vi.fn(),
  },
  errorMessage: vi.fn(),
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const notification = {
  id: "n1",
  user_id: "u1",
  workspace_id: "ws-1",
  kind: "doc.created",
  subject_type: "doc",
  subject_id: "doc-1",
  subject_title: "Spec",
  read: false,
  created_at: "2026-08-12T12:00:00Z",
};

const wrapper = ({ children }: { children: ReactNode }) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
};

beforeEach(() => {
  vi.mocked(toast.error).mockClear();
  vi.mocked(api.get).mockReset();
  vi.mocked(api.post).mockReset();
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

describe("useFetchInbox", () => {
  it("loads the selected workspace's notifications", async () => {
    vi.mocked(api.get).mockResolvedValue({ data: [notification] });
    const { result } = renderHook(() => useFetchInbox(), { wrapper });
    await waitFor(() => expect(result.current.data?.map((e) => e.key)).toEqual(["doc:doc-1"]));
    expect(api.get).toHaveBeenCalledWith("/api/notifications", { params: { workspace_id: "ws-1" } });
  });
});

describe("useMarkNotificationsRead on the click", () => {
  const inbox = [notification, { ...notification, id: "n2", subject_id: "doc-2" }];
  const unread = { count: 3, workspaces: { "ws-1": 2, "ws-2": 1 } };
  const seed = () =>
    seeded([
      [["getNotifications", "ws-1"], inbox],
      [["getUnreadCount", "ws-1"], { count: 2, workspaces: { "ws-1": 2 } }],
      [["getUnreadCount"], unread],
    ]);
  const render = (client: QueryClient) =>
    renderHook(() => useMarkNotificationsRead(), { wrapper: ({ children }) => <QueryClientProvider client={client}>{children}</QueryClientProvider> });

  it("clears the row's dot and drops every badge before the server answers", async () => {
    vi.mocked(api.post).mockReturnValue(new Promise(() => {}));
    const client = seed();
    render(client).result.current.mutate(["n1"]);
    await waitFor(() => expect(client.getQueryData<Notification[]>(["getNotifications", "ws-1"])?.map((n) => n.read)).toEqual([true, false]));
    expect(client.getQueryData(["getUnreadCount", "ws-1"])).toEqual({ count: 1, workspaces: { "ws-1": 1 } });
    expect(client.getQueryData(["getUnreadCount"])).toEqual({ count: 2, workspaces: { "ws-1": 1, "ws-2": 1 } });
  });

  it("puts the dots and badges back and toasts a refusal", async () => {
    vi.mocked(api.post).mockRejectedValue(new Error("boom"));
    const client = seed();
    vi.spyOn(client, "invalidateQueries").mockResolvedValue();
    await render(client).result.current.mutateAsync(["n1", "n2"]).catch(() => {});
    expect(client.getQueryData(["getNotifications", "ws-1"])).toEqual(inbox);
    expect(client.getQueryData(["getUnreadCount"])).toEqual(unread);
    expect(toast.error).toHaveBeenCalledTimes(1);
  });
});

describe("useMarkAllNotificationsRead", () => {
  it("marks only the selected workspace read", async () => {
    vi.mocked(api.post).mockResolvedValue({ data: undefined });
    const { result } = renderHook(() => useMarkAllNotificationsRead(), { wrapper });
    await result.current.mutateAsync();
    expect(api.post).toHaveBeenCalledWith("/api/notifications/read-all", undefined, {
      params: { workspace_id: "ws-1" },
    });
  });
});

describe("the notification follower", () => {
  const row = (id: string, subject: string, folder: string) =>
    ({
    ...notification,
    id,
    subject_type: "doc",
    subject_id: subject,
    folder_id: folder,
    folder_name: "Specs",
    folder_is_default: false,
    }) as Notification;
  const inboxes = () =>
    seeded([
      [["getNotifications", "ws-1"], [row("n-1", "d-1", "f-1")]],
      [["getNotifications", "ws-2"], [row("n-2", "d-2", "f-2")]],
    ]);

  it("refetches only the inbox with a row about a moved doc", async () => {
    const client = inboxes();
    await followFrame(notificationFollower, "doc.moved", { doc: { id: "d-1" }, from_folder_id: "f-1" }, client);
    expect([isStale(client, ["getNotifications", "ws-1"]), isStale(client, ["getNotifications", "ws-2"])]).toEqual([true, false]);
  });

  it("renames a folder on the inbox rows grouped under it without a request", async () => {
    const client = inboxes();
    await followFrame(notificationFollower, "doc.folder.updated", { folder: { id: "f-2", project_id: "p-1", name: "Plans", is_default: false } }, client);
    expect(client.getQueryData<Notification[]>(["getNotifications", "ws-2"])?.[0]?.folder_name).toBe("Plans");
    expect(isStale(client, ["getNotifications", "ws-2"])).toBe(false);
  });

  // A folder moved out of someone's sight comes without its name, and their rows must not lose theirs to it.
  it("refetches the inbox grouped under a folder whose frame has no name", async () => {
    const client = inboxes();
    await followFrame(notificationFollower, "doc.folder.updated", { folder: { id: "f-2", project_id: "p-1", parent_id: "f-9" }, previous_parent_id: "" }, client);
    expect(client.getQueryData<Notification[]>(["getNotifications", "ws-2"])?.[0]?.folder_name).toBe("Specs");
    expect(isStale(client, ["getNotifications", "ws-2"])).toBe(true);
  });

  const views = [["getNotifications", "ws-1"], ["getNotifications", "ws-2"], ["getUnreadCount", "ws-1"], ["getUnreadCount", "ws-2"], ["getUnreadCount"]];

  it.each([["doc", true], ["folder", true], ["stack", true], ["project", true], ["play", false]])("after a role's rule on a %s, reads every inbox and badge again: %s", async (type, again) => {
    const client = inboxes();
    for (const key of views.slice(2)) client.setQueryData(key, { count: 0, workspaces: {} });
    await followFrame(notificationFollower, "access.grant.changed", { resource_type: type, resource_id: "x-1", role_id: "r-1" }, client);
    expect(views.map((key) => isStale(client, key))).toEqual(views.map(() => again));
  });

  it.each(["doc.trashed", "doc.restored", "service.deleted", "ticket.deleted", "memory.deleted"])("reads every inbox and badge again once for a burst of %s", async (topic) => {
    vi.useFakeTimers();
    try {
      const client = inboxes();
      for (const key of views.slice(2)) client.setQueryData(key, { count: 0, workspaces: {} });
      const read = vi.spyOn(client, "invalidateQueries");
      for (const id of ["x-1", "x-2"]) await followFrame(notificationFollower, topic, { id, project_id: "p-1", doc: { id } }, client);
      expect(read).not.toHaveBeenCalled();
      await vi.advanceTimersByTimeAsync(burstQuietMs);
      expect(views.map((key) => isStale(client, key))).toEqual(views.map(() => true));
      expect(read).toHaveBeenCalledTimes(2);
    } finally {
      vi.useRealTimers();
    }
  });

  it("leaves every workspace's inbox alone for a notice that belongs to none", async () => {
    const client = inboxes();
    for (const key of views.slice(2)) client.setQueryData(key, { count: 0, workspaces: {} });
    await followFrame(notificationFollower, "notification.created", { user_ids: ["u-me"], workspace_id: "" }, client);
    expect(views.map((key) => isStale(client, key))).toEqual([false, false, false, false, true]);
  });
});
