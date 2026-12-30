import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, userEvent, waitFor } from "@testing-library/react-native";

import { api } from "@/api/client";
import { DocMenuSheet } from "@/components/docs/DocMenuSheet";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));
const mockRouter = { back: jest.fn(), push: jest.fn(), replace: jest.fn() };
jest.mock("expo-router", () => ({ useRouter: () => mockRouter, useLocalSearchParams: () => ({ docId: "doc-1", projectId: "proj-1" }) }));

const renderSheet = async (permissions: string[]) => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  jest.mocked(api.get).mockImplementation(async (path: string) => {
    if (path === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (path === "/api/workspaces/ws-1/me") return { role_name: "Member", permissions, show_locked_actions: false };
    if (path === "/api/docs/doc-1") return { id: "doc-1", project_id: "proj-1", folder_id: "f-1", title: "Booking app", body: "", version: 3, archived: false, locked: false };
    throw new Error(`unexpected GET ${path}`);
  });
  await render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <DocMenuSheet />
    </QueryClientProvider>,
  );
};

test("someone who can write tickets gets Report a problem, which opens the report sheet for this doc", async () => {
  await renderSheet(["docs:read", "tickets:write"]);

  await userEvent.setup().press(await screen.findByRole("button", { name: "Report a problem" }));

  expect(mockRouter.replace).toHaveBeenCalledWith({ pathname: "/more/docs/report", params: { docId: "doc-1", projectId: "proj-1" } });
});

test("a reader who can write neither tickets nor comments gets no Report a problem and no Comment, and still the rest", async () => {
  await renderSheet(["docs:read"]);
  await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/workspaces/ws-1/me"));
  await act(async () => {});

  expect(screen.queryByRole("button", { name: "Report a problem" })).toBeNull();
  expect(screen.queryByRole("button", { name: /^Comment/ })).toBeNull();
  expect(screen.getByRole("button", { name: "Share link" })).toBeTruthy();
  expect(screen.getByRole("button", { name: "Plays and runs" })).toBeTruthy();
});
