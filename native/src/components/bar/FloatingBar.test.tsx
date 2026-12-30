import { focusManager, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, userEvent } from "@testing-library/react-native";
import type { BottomTabBarProps } from "expo-router/js-tabs";

import { api } from "@/api/client";
import { FloatingBar } from "@/components/bar/FloatingBar";
import { useBarStore } from "@/components/bar/barSpace";
import { dispatch } from "@/hooks/useLiveEvents";
import { followReturns } from "@/lib/returnReads";
import { useWorkspaceStore } from "@/stores/workspaceStore";

const mockNavigate = jest.fn();
jest.mock("expo-router", () => ({
  useRouter: () => ({ navigate: mockNavigate, push: mockNavigate }),
  usePathname: () => "/inbox",
  useFocusEffect: () => undefined,
}));
jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));

const NAMES = ["inbox", "chat", "board", "deploys", "more"];
const navigation = { emit: () => ({ defaultPrevented: false }), navigate: jest.fn() };

const renderBar = async (permissions: string[]) => {
  jest.mocked(api.get).mockImplementation((url: string) => {
    if (url === "/api/workspaces") return Promise.resolve([{ id: "ws-1", name: "Acme" }]);
    if (url === "/api/workspaces/ws-1/me") return Promise.resolve({ role_name: "Client", permissions, roles: [] });
    if (url.startsWith("/api/notifications/unread-count")) return Promise.resolve({ count: 3 });
    return Promise.resolve([]);
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const state = { index: 0, routes: NAMES.map((name) => ({ key: name, name })) };
  await render(
    <QueryClientProvider client={client}>
      <FloatingBar {...({ state, navigation, descriptors: {}, insets: {} } as unknown as BottomTabBarProps)} />
    </QueryClientProvider>,
  );
  await screen.findByRole("tab", { name: "Inbox, 3 unread" });
  await act(async () => {});
  return client;
};

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  useBarStore.setState({ hiders: 0 });
  jest.clearAllMocks();
});

test("a viewer who can read neither tickets nor stacks nor plays gets no Board, Deploys or Now, in the bar or its menu", async () => {
  await renderBar([]);

  expect(screen.queryByRole("tab", { name: "Board" })).toBeNull();
  expect(screen.queryByRole("tab", { name: "Deploys" })).toBeNull();
  expect(screen.queryByRole("button", { name: /^Now/ })).toBeNull();

  await userEvent.press(screen.getByRole("tab", { name: "Menu" }));
  expect(screen.getByRole("menuitem", { name: "Docs" })).toBeTruthy();
  expect(screen.queryByRole("menuitem", { name: "Board" })).toBeNull();
  expect(screen.queryByRole("menuitem", { name: "Plays" })).toBeNull();
});

test("a place picked in the menu opens it and closes the menu", async () => {
  await renderBar(["tickets:read", "stacks:read", "plays:read"]);

  await userEvent.press(screen.getByRole("tab", { name: "Menu" }));
  await userEvent.press(screen.getByRole("menuitem", { name: "Plays" }));

  expect(mockNavigate).toHaveBeenCalledWith("/more/plays");
  expect(screen.queryByRole("menuitem", { name: "Plays" })).toBeNull();
});

test("the bar steps aside while a screen's own footer is up", async () => {
  await renderBar([]);

  let release = () => undefined as void;
  await act(async () => {
    release = useBarStore.getState().hide();
  });
  expect(screen.queryByRole("tab", { name: "Chat" })).toBeNull();

  await act(async () => release());
  expect(screen.getByRole("tab", { name: "Chat" })).toBeTruthy();
});

// A ticket or a thread hides the bar and going back shows it, so what it reads on the way is sent with every one opened.
test("showing the bar again reads nothing, unless a run moved or the app came back meanwhile", async () => {
  const client = await renderBar(["plays:read"]);
  followReturns(client);
  const plays = () => jest.mocked(api.get).mock.calls.filter(([url]) => url === "/api/workspaces/ws-1/plays").length;
  const aside = async (meanwhile: () => void = () => undefined) => {
    jest.mocked(api.get).mockClear();
    let release = () => undefined as void;
    await act(async () => {
      release = useBarStore.getState().hide();
    });
    await act(async () => meanwhile());
    const hidden = plays();
    await act(async () => release());
    return { hidden, shown: plays() };
  };

  await aside();
  expect(jest.mocked(api.get).mock.calls).toEqual([]);
  const frame = { trail_id: "r-1", play_id: "pl-1", target_type: "ticket", target_id: "t-1", state: "running", question: null, ended_at: null, last_error: "", starter_id: "me", project_id: "p-1", workspace_id: "ws-1" };
  expect(await aside(() => dispatch(client)({ topic: "play.run", type: "direct", payload: frame }))).toEqual({ hidden: 0, shown: 1 });
  expect(await aside(() => [false, true].forEach((front) => focusManager.setFocused(front)))).toEqual({ hidden: 0, shown: 1 });
  focusManager.setFocused(undefined);
});
