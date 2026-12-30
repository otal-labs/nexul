import { act, renderHook, waitFor } from "@testing-library/react-native";
import * as Notifications from "expo-notifications";

import { api } from "@/api/client";
import { getNotificationsKey } from "@/hooks/NotificationHooks";
import { getMyRoleKey } from "@/hooks/WorkspaceHooks";
import { dropAnswers } from "@/lib/keptAnswers";
import { queryClient } from "@/lib/queryClient";
import type { Notification } from "@/models/Notification";
import { answerFromAction } from "@/push/questionPush";
import { usePushNotificationRouting } from "@/push/usePushNotificationRouting";

const mockPush = jest.fn();
jest.mock("expo-router", () => ({ useRouter: () => ({ push: mockPush }), useNavigationContainerRef: () => ({ getRootState: () => undefined }) }));

let responseListener: ((response: unknown) => void) | undefined;
jest.mock("expo-notifications", () => ({
  DEFAULT_ACTION_IDENTIFIER: "expo.modules.notifications.actions.DEFAULT",
  getLastNotificationResponse: jest.fn(() => null),
  clearLastNotificationResponse: jest.fn(),
  addNotificationResponseReceivedListener: jest.fn((listener: (response: unknown) => void) => {
    responseListener = listener;
    return { remove: jest.fn() };
  }),
}));

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));

jest.mock("@/push/questionPush", () => ({ answerFromAction: jest.fn(async () => true) }));

const notification: Notification = {
  id: "n1",
  user_id: "u1",
  workspace_id: "ws-1",
  kind: "ticket.assigned",
  subject_type: "ticket",
  subject_id: "t1",
  subject_title: "Fix login",
  read: false,
  created_at: "2026-01-01T00:00:00.000Z",
};

const ticketReader = { role_name: "Member", permissions: ["tickets:read"] };

const respond = (data: { notification_id: string }) => ({
  actionIdentifier: "expo.modules.notifications.actions.DEFAULT",
  notification: { request: { content: { data } } },
});

// The read is dropped when the viewer's access narrows under it, which says nothing of the ticket tapped.
test("a tapped ticket still opens when the role read is dropped on the way", async () => {
  queryClient.clear();
  mockPush.mockReset();
  queryClient.setQueryData([getNotificationsKey, "ws-1"], [notification]);
  jest.mocked(api.get).mockReset().mockReturnValueOnce(new Promise(() => undefined)).mockResolvedValue(ticketReader);
  await renderHook(() => usePushNotificationRouting());
  responseListener?.(respond({ notification_id: "n1" }));
  await waitFor(() => expect(api.get).toHaveBeenCalledTimes(1));

  dropAnswers(queryClient);

  await waitFor(() => expect(mockPush).toHaveBeenNthCalledWith(2, "/board/ticket/t1", { withAnchor: true }));
});

describe("usePushNotificationRouting", () => {
  beforeEach(() => {
    mockPush.mockReset();
    queryClient.clear();
    responseListener = undefined;
    jest.mocked(api.get).mockReset();
    jest.mocked(Notifications.getLastNotificationResponse).mockReturnValue(null);
  });

  test("a warm tap finds the notification the Inbox already holds, opens the Inbox, then its subject", async () => {
    queryClient.setQueryData([getNotificationsKey, "ws-1"], [notification]);
    queryClient.setQueryData([getMyRoleKey, "ws-1"], ticketReader);
    await renderHook(() => usePushNotificationRouting());

    responseListener?.(respond({ notification_id: "n1" }));

    await waitFor(() => expect(mockPush).toHaveBeenNthCalledWith(2, "/board/ticket/t1", { withAnchor: true }));
    expect(mockPush).toHaveBeenNthCalledWith(1, "/inbox");
    expect(jest.mocked(api.get).mock.calls).toEqual([["/api/tickets/t1"]]);
  });

  test("a tap on a meeting notification opens it from the Inbox without reading the viewer's role", async () => {
    queryClient.setQueryData([getNotificationsKey, "ws-1"], [{ ...notification, kind: "meeting.reminder", subject_type: "meeting", subject_id: "m-1" }]);
    await renderHook(() => usePushNotificationRouting());

    responseListener?.(respond({ notification_id: "n1" }));

    await waitFor(() => expect(mockPush).toHaveBeenNthCalledWith(2, "/more/calendar/m-1", { withAnchor: true }));
    expect(mockPush).toHaveBeenNthCalledWith(1, "/inbox");
    expect(api.get).not.toHaveBeenCalled();
  });

  test("a cold start with a pending response asks the server and routes the same way", async () => {
    jest.mocked(api.get).mockImplementation(async (path) => (path === "/api/notifications" ? [notification] : ticketReader));
    jest.mocked(Notifications.getLastNotificationResponse).mockReturnValue(respond({ notification_id: "n1" }) as never);

    await renderHook(() => usePushNotificationRouting());

    await waitFor(() => expect(mockPush).toHaveBeenNthCalledWith(2, "/board/ticket/t1", { withAnchor: true }));
    expect(Notifications.clearLastNotificationResponse).toHaveBeenCalled();
  });

  test("an unknown notification id still opens the Inbox and stops there", async () => {
    queryClient.setQueryData([getNotificationsKey, "ws-1"], [notification]);
    jest.mocked(api.get).mockResolvedValue([notification]);
    await renderHook(() => usePushNotificationRouting());

    responseListener?.(respond({ notification_id: "missing" }));

    await waitFor(() => expect(mockPush).toHaveBeenCalledWith("/inbox"));
    expect(mockPush).toHaveBeenCalledTimes(1);
  });

  // The Board tab, where a ticket opens, is closed to a viewer without tickets:read, as in the Inbox.
  test("a tap on a ticket notification stops at the Inbox for a viewer without tickets:read", async () => {
    queryClient.setQueryData([getNotificationsKey, "ws-1"], [notification]);
    queryClient.setQueryData([getMyRoleKey, "ws-1"], { role_name: "Guest", permissions: ["docs:read"] });
    await renderHook(() => usePushNotificationRouting());

    await act(async () => responseListener?.(respond({ notification_id: "n1" })));

    expect(mockPush).toHaveBeenCalledWith("/inbox");
    expect(mockPush).toHaveBeenCalledTimes(1);
  });

  test("a tap on a project-settings notification reads the viewer's role, since it opens under the Board", async () => {
    queryClient.setQueryData([getNotificationsKey, "ws-1"], [{ ...notification, kind: "mail.dropped", subject_type: "mail_address", subject_id: "p-1" }]);
    queryClient.setQueryData([getMyRoleKey, "ws-1"], ticketReader);
    await renderHook(() => usePushNotificationRouting());

    responseListener?.(respond({ notification_id: "n1" }));

    await waitFor(() => expect(mockPush).toHaveBeenNthCalledWith(2, { pathname: "/board/project/[id]", params: { id: "p-1" } }, { withAnchor: true }));
  });

  // The run is found by the screen it opens on, so the tap waits for no read of its own.
  test.each([
    ["ticket", "t1", "/board/run/[id]"],
    ["doc", "d1", "/more/runs/[id]"],
  ])("a needs-your-answer push on a %s opens the run's screen before any read", async (type, target, pathname) => {
    queryClient.setQueryData([getNotificationsKey, "ws-1"], [{ ...notification, kind: "play.run_waiting", subject_type: type, subject_id: target }]);
    queryClient.setQueryData([getMyRoleKey, "ws-1"], ticketReader);
    await renderHook(() => usePushNotificationRouting());

    await act(async () => responseListener?.(respond({ notification_id: "n1" })));

    expect(mockPush).toHaveBeenNthCalledWith(2, { pathname, params: { id: "waiting", type, target } }, { withAnchor: true });
    expect(api.get).not.toHaveBeenCalled();
  });

  test("a question's button pressed while the app is open answers it and opens nothing", async () => {
    queryClient.setQueryData([getNotificationsKey, "ws-1"], [notification]);
    await renderHook(() => usePushNotificationRouting());
    const press = { ...respond({ notification_id: "n1" }), actionIdentifier: "1" };

    await act(async () => responseListener?.(press));

    expect(answerFromAction).toHaveBeenCalledWith(press);
    expect(mockPush).not.toHaveBeenCalled();
  });
});
