import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, userEvent, waitFor } from "@testing-library/react-native";

import { api } from "@/api/client";
import { ThreadMenuSheet } from "@/components/chat/ThreadMenuSheet";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));

const mockRouter = { back: jest.fn(), push: jest.fn(), replace: jest.fn() };
jest.mock("expo-router", () => ({ useRouter: () => mockRouter, useLocalSearchParams: () => ({ conversationId: "c1" }) }));

let permissions: string[];

const renderSheet = async () => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  jest.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/me") return { role_name: "Member", permissions, show_locked_actions: false };
    if (url === "/api/chat/conversations?workspace_id=ws-1") return [{ id: "c1", workspace_id: "ws-1", kind: "channel", name: "checkout" }];
    if (url === "/api/auth/me") return { user: { id: "me", login: "alice" } };
    if (url === "/api/workspaces/ws-1/people") return { people: [] };
    return [];
  });
  await render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity } } })}>
      <ThreadMenuSheet />
    </QueryClientProvider>,
  );
};

test("whoever may read bots gets to the thread's from its menu", async () => {
  permissions = ["botwebhook:read"];
  await renderSheet();

  await userEvent.press(await screen.findByRole("button", { name: /^Bots/ }));

  expect(mockRouter.push).toHaveBeenCalledWith({ pathname: "/chat/bots/[id]", params: { id: "c1" } });
});

test("a role that can't read bots isn't told of them", async () => {
  permissions = [];
  await renderSheet();
  await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/workspaces/ws-1/me"));
  await act(async () => {});

  expect(screen.getByRole("button", { name: /^Scheduled messages/ })).toBeTruthy();
  expect(screen.queryByRole("button", { name: /^Bots/ })).toBeNull();
});
