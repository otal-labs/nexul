import { QueryClientProvider } from "@tanstack/react-query";
import { router, Slot, Stack } from "expo-router";
import { Tabs } from "expo-router/js-tabs";
import { act, renderRouter, screen } from "expo-router/testing-library";

import { api } from "@/api/client";
import BoardLayout from "@/app/(tabs)/board/_layout";
import { Text } from "@/components/ui/text";
import { useEnsureWorkspaceSelected, workspacesQuery } from "@/hooks/WorkspaceHooks";
import { queryClient } from "@/lib/queryClient";
import type { Workspace } from "@/models/Workspace";
import { usePushNotificationRouting } from "@/push/usePushNotificationRouting";
import { useWorkspaceStore } from "@/stores/workspaceStore";

let mockTap: ((response: unknown) => void) | undefined;
jest.mock("expo-notifications", () => ({
  DEFAULT_ACTION_IDENTIFIER: "default",
  getLastNotificationResponse: () => null,
  clearLastNotificationResponse: () => undefined,
  addNotificationResponseReceivedListener: (listener: (response: unknown) => void) => {
    mockTap = listener;
    return { remove: () => undefined };
  },
}));
jest.mock("expo-network", () => ({
  addNetworkStateListener: () => ({ remove: () => undefined }),
  getNetworkStateAsync: () => Promise.resolve({ isConnected: true }),
}));
jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));
jest.mock("@/push/questionPush", () => ({ answerFromAction: jest.fn() }));

const RootLayout = () => {
  usePushNotificationRouting();
  return (
    <QueryClientProvider client={queryClient}>
      <Slot />
    </QueryClientProvider>
  );
};

const TabsLayout = () => {
  useEnsureWorkspaceSelected();
  return <Tabs />;
};

// The app's own router shape, with its real gate on the Board: Acme gives the viewer no tickets, Beta does.
const renderApp = () =>
  renderRouter(
    {
      _layout: RootLayout,
      "(tabs)/_layout": TabsLayout,
      "(tabs)/inbox/_layout": () => <Stack />,
      "(tabs)/inbox/index": () => <Text>Inbox list</Text>,
      "(tabs)/more/_layout": () => <Stack />,
      "(tabs)/more/index": () => <Text>More list</Text>,
      "(tabs)/more/doc": () => <Text>Doc of Acme</Text>,
      "(tabs)/board/_layout": BoardLayout,
      "(tabs)/board/index": () => <Text>Board list</Text>,
      "(tabs)/board/ticket/[id]": () => <Text>Ticket of Beta</Text>,
    },
    { initialUrl: "/more/doc" },
  );

// The router moves on timers renderRouter fakes.
const settle = (step: () => void) =>
  act(async () => {
    step();
    await jest.runAllTimersAsync();
  });

const notice = (workspaceId: string) => ({ id: "n1", workspace_id: workspaceId, kind: "ticket.assigned", subject_type: "ticket", subject_id: "t1", subject_title: "Fix login" });

const tap = () => mockTap?.({ actionIdentifier: "default", notification: { request: { content: { data: { notification_id: "n1" } } } } });

const respondWith = (workspaceId: string) =>
  jest.mocked(api.get).mockImplementation(async (path: string) => {
    if (path === "/api/workspaces") return [{ id: "ws-acme", name: "Acme" }, { id: "ws-beta", name: "Beta" }];
    if (path === "/api/notifications") return [notice(workspaceId)];
    return { role_name: "Member", permissions: path === "/api/workspaces/ws-acme/me" ? ["docs:read"] : ["tickets:read"] };
  });

describe("a push from another workspace", () => {
  beforeEach(() => {
    queryClient.clear();
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-acme" });
  });

  test("opens its ticket in its own workspace, and leaves no screen of the old one behind", async () => {
    respondWith("ws-beta");
    await renderApp();
    expect(await screen.findByText("Doc of Acme")).toBeTruthy();

    await settle(tap);
    expect(useWorkspaceStore.getState().selectedWorkspaceId).toBe("ws-beta");
    expect(await screen.findByText("Ticket of Beta")).toBeTruthy();
    await settle(() => router.navigate("/more"));
    expect(await screen.findByText("More list")).toBeTruthy();
    expect(screen.queryByText("Doc of Acme", { includeHiddenElements: true })).toBeNull();
  });

  test("opens in a workspace the viewer joined since the list was read", async () => {
    respondWith("ws-beta");
    queryClient.setQueryData(workspacesQuery.options().queryKey, [{ id: "ws-acme", name: "Acme" }] as Workspace[]);
    await renderApp();
    expect(await screen.findByText("Doc of Acme")).toBeTruthy();

    await settle(tap);

    expect(useWorkspaceStore.getState().selectedWorkspaceId).toBe("ws-beta");
    expect(await screen.findByText("Ticket of Beta")).toBeTruthy();
  });

  test("of a workspace the viewer has left keeps the one they are in", async () => {
    respondWith("ws-gone");
    await renderApp();
    expect(await screen.findByText("Doc of Acme")).toBeTruthy();

    await settle(tap);

    expect(useWorkspaceStore.getState().selectedWorkspaceId).toBe("ws-acme");
  });
});
