import { QueryClient, QueryClientProvider, notifyManager } from "@tanstack/react-query";
import { render, screen, userEvent } from "@testing-library/react-native";

import { api } from "@/api/client";
import { PlayScreen } from "@/components/plays/PlayScreen";
import type { WorkspacePlay } from "@/models/Play";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("expo-secure-store", () => ({ getItem: () => null, setItem: jest.fn(), deleteItemAsync: jest.fn() }));
jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));
const mockRouter = { push: jest.fn(), back: jest.fn() };
jest.mock("expo-router", () => ({ useRouter: () => mockRouter, useLocalSearchParams: () => ({ id: "pl-1" }) }));

notifyManager.setScheduler((callback) => callback());

const play = {
  id: "pl-1", workspace_id: "ws-1", label: "Fix with AI", type: "ticket", description: "", instructions: "", enabled: true, show_when_stage: "progress",
  excluded_project_ids: [], repository: "app", builtin_key: "", can_run: true, auto_plays_on: 1,
  last_run: { state: "done", started_at: "2026-10-01T10:00:00Z" }, runs_7d: 12, failed_7d: 0, waiting: 0, running: 0,
} satisfies WorkspacePlay;

const run = (i: number) => ({
  id: `r-${i}`, workspace_id: "ws-1", play_id: "pl-1", play_label: "Fix with AI", target_type: "ticket", target_id: `t-${i}`, target_key: `WEB-${i}`,
  target_title: `Ticket ${i}`, auto_play_id: "", project_id: "p-1", starter_id: "alice", custom_instructions: "", state: "done",
  started_at: "2026-10-01T10:00:00Z", ended_at: "2026-10-01T10:05:00Z", last_error: "", activity: [],
});

let plays: WorkspacePlay[];

const reads = () => jest.mocked(api.get).mock.calls.map(([url]) => url);

const renderPlay = () =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <PlayScreen />
    </QueryClientProvider>,
  );

beforeEach(() => {
  plays = [play];
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/auth/me") return { user: { id: "alice", login: "alice", name: "Alice" } };
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/me") return { role_name: "Developer", permissions: ["plays:read", "autoplays:read"], show_locked_actions: false };
    if (url === "/api/workspaces/ws-1/plays") return plays;
    if (url === "/api/workspaces/ws-1/plays/pl-1/auto-plays") return [];
    if (url === "/api/plays/queued?play_id=pl-1") return [];
    if (url === "/api/plays/runs?play_id=pl-1&limit=5&state=waiting") return { items: [], total: 0 };
    if (url === "/api/plays/runs?play_id=pl-1&limit=10") return { items: Array.from({ length: 10 }, (_, i) => run(i)), total: 12 };
    if (url === "/api/plays/runs?play_id=pl-1&limit=20") return new Promise(() => undefined);
    throw new Error(`unexpected GET ${url}`);
  });
});

test("a play that was deleted, or that the viewer's role no longer sees, says it is gone", async () => {
  plays = [];
  await renderPlay();

  expect(await screen.findByText("This play is gone")).toBeTruthy();
});

test("what starts a play and how its runs went are read only once they are opened", async () => {
  await renderPlay();
  const auto = await screen.findByRole("button", { name: "Auto plays, 1 on" });
  expect(reads().filter((url) => /auto-plays|stats/.test(url))).toEqual([]);

  await userEvent.setup().press(auto);

  expect(await screen.findByText("It never starts by itself")).toBeTruthy();
});

test("the runs already listed stay while a longer page is on its way", async () => {
  await renderPlay();
  await screen.findByText("Ticket 0");

  await userEvent.setup().press(screen.getByRole("button", { name: "Show more" }));

  expect(reads()).toContain("/api/plays/runs?play_id=pl-1&limit=20");
  expect(screen.getByText("Ticket 0")).toBeTruthy();
});
