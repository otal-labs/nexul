import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen } from "@testing-library/react-native";

import { api } from "@/api/client";
import { CatalogScreen } from "@/components/deploys/CatalogScreen";
import { dispatch } from "@/hooks/useLiveEvents";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));

const mockPush = jest.fn();
jest.mock("expo-router", () => ({ useRouter: () => ({ push: mockPush }) }));

const entry = (id: string, failing: string[], over: object = {}) => ({
  id, name: id, machine: "m1", owner: "alice", health: "ok", last_deploy: null, open_tickets: 0, runbooks: 0,
  scorecard: { score: 7 - failing.length, total: 7, failing }, ...over,
});

let catalog: unknown = [entry("api", []), entry("worker", ["owner", "runbook"], { owner: "", health: "down" }), entry("cron", ["runbook"])];

const mockGet = (url: string) => {
  if (url === "/api/workspaces") return Promise.resolve([{ id: "ws-1", name: "Acme" }]);
  if (url === "/api/stacks/catalog?workspace_id=ws-1") return catalog instanceof Error ? Promise.reject(catalog) : Promise.resolve(catalog);
  throw new Error(`unexpected GET ${url}`);
};

const renderScreen = async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await render(
    <QueryClientProvider client={client}>
      <CatalogScreen />
    </QueryClientProvider>,
  );
  return client;
};

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  catalog = [entry("api", []), entry("worker", ["owner", "runbook"], { owner: "", health: "down" }), entry("cron", ["runbook"])];
  jest.mocked(api.get).mockReset().mockImplementation(mockGet);
  mockPush.mockReset();
});

describe("CatalogScreen", () => {
  test("a catalog the server refuses shows its reason, not an empty list", async () => {
    catalog = new Error("You can't read stacks in this workspace.");
    await renderScreen();

    expect(await screen.findByText("You can't read stacks in this workspace.")).toBeTruthy();
    expect(screen.queryByText("No stacks yet")).toBeNull();
  });

  test("a rule's chip keeps only the stacks missing it, and only rules some stack misses get a chip", async () => {
    await renderScreen();
    await screen.findByText("api");

    expect(screen.queryByRole("switch", { name: "Only stacks missing backups" })).toBeNull();
    await fireEvent.press(screen.getByRole("switch", { name: "Only stacks missing owner" }));

    expect(screen.getByText("worker")).toBeTruthy();
    expect(screen.queryByText("api")).toBeNull();
    expect(screen.queryByText("cron")).toBeNull();
  });

  test("tapping a score lists the rules that stack misses, and a passing score has nothing to open", async () => {
    await renderScreen();
    await screen.findByText("worker");

    expect(screen.queryByRole("button", { name: /rules api misses/ })).toBeNull();
    await fireEvent.press(screen.getByRole("button", { name: "Score 5 of 7. Show the rules worker misses" }));

    expect(screen.getByText("Misses 2 of 7")).toBeTruthy();
    expect(screen.getByText("Owner")).toBeTruthy();
    expect(screen.getByText("Runbook")).toBeTruthy();
  });

  test("a failing check rescores the list live", async () => {
    const client = await renderScreen();
    await screen.findByText("api");

    catalog = [entry("api", ["health_check"], { health: "down" }), entry("worker", ["owner", "runbook"], { owner: "", health: "down" }), entry("cron", ["runbook"])];
    await act(async () => {
      dispatch(client)({ topic: "stack.check_failed", type: "event", payload: { stack_id: "api" } } as never);
    });

    expect(await screen.findByRole("button", { name: "Score 6 of 7. Show the rules api misses" })).toBeTruthy();
  });
});
