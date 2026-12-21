import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, userEvent } from "@testing-library/react-native";

import { api } from "@/api/client";
import { MemoriesScreen } from "@/components/memory/MemoriesScreen";
import { dispatch } from "@/hooks/useLiveEvents";
import type { Memory } from "@/models/Memory";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));
const mockPush = jest.fn();
jest.mock("expo-router", () => ({ Stack: { Screen: () => null }, useRouter: () => ({ push: mockPush }) }));

const memory = (id: string, title: string, unpublished: boolean): Memory => ({
  id,
  workspace_id: "ws-1",
  project_id: "p-1",
  title,
  when_to_use: "",
  body: "",
  version: 2,
  updated_at: "2026-12-20T10:00:00Z",
  state: "published",
  unpublished_changes: unpublished,
  published_version: unpublished ? 1 : 2,
});

const listUrl = "/api/memories?workspace_id=ws-1";
const listReads = () => jest.mocked(api.get).mock.calls.filter(([url]) => url === listUrl).length;

let client: QueryClient;

beforeEach(() => {
  mockPush.mockReset();
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  jest.mocked(api.get).mockReset();
  jest.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === listUrl) return [memory("m-1", "Deploy checklist", true), memory("m-2", "Code style", false)];
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url.startsWith("/api/projects?")) return [{ id: "p-1", name: "Acme App", prefix: "ACME" }];
    throw new Error(`unexpected ${url}`);
  });
});

test("only a memory with unpublished changes carries the dot, and a row opens its memory", async () => {
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await render(
    <QueryClientProvider client={client}>
      <MemoriesScreen />
    </QueryClientProvider>,
  );

  expect(await screen.findByRole("button", { name: "Deploy checklist, unpublished changes" })).toBeTruthy();
  await userEvent.setup().press(screen.getByRole("button", { name: "Code style" }));
  expect(mockPush).toHaveBeenCalledWith("/more/memories/m-2");
});

test("a save frame for another workspace refetches nothing, and one for this workspace refetches the list", async () => {
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await render(
    <QueryClientProvider client={client}>
      <MemoriesScreen />
    </QueryClientProvider>,
  );
  await screen.findByText("Deploy checklist");
  const before = listReads();
  const saved = (workspaceId: string) => ({ topic: "memory.updated", type: "event", payload: { memory: { ...memory("m-1", "Deploy checklist", true), workspace_id: workspaceId } } });

  await act(async () => dispatch(client)(saved("ws-2")));
  expect(listReads()).toBe(before);
  await act(async () => dispatch(client)(saved("ws-1")));
  expect(listReads()).toBe(before + 1);
});
