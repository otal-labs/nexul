import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, userEvent } from "@testing-library/react-native";

import { api } from "@/api/client";
import { DeploysScreen } from "@/components/deploys/DeploysScreen";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));

const mockPush = jest.fn();
jest.mock("expo-router", () => ({ useRouter: () => ({ push: mockPush }) }));

const stacks = [
  { id: "s-1", project_id: "p-1", name: "api", machine: "hetzner-1", strategy: "run", managed: true },
  { id: "s-2", project_id: "p-1", name: "worker", machine: "hetzner-2", strategy: "run", managed: true },
];

const deploysByStack: Record<string, unknown[]> = {
  "s-1": [
    { id: "d-1", stack_id: "s-1", image: "api:1", status: "healthy", created_at: "2026-09-28T10:00:00Z" },
    { id: "d-2", stack_id: "s-1", image: "api:2", status: "failed", created_at: "2026-09-29T10:00:00Z" },
  ],
  "s-2": [],
};

let catalog: { id: string; health: string }[];
let refused: string | undefined;

// Stacks answer only when scoped to the selected workspace, so the list never shows another workspace's.
const mockGet = (url: string) => {
  if (url === "/api/workspaces") return Promise.resolve([{ id: "ws-1", name: "Acme" }]);
  if (url === "/api/stacks?workspace_id=ws-1") return Promise.resolve(stacks);
  if (url === "/api/stacks/catalog?workspace_id=ws-1") return Promise.resolve(catalog);
  const match = /\/api\/stacks\/(.+)\/deploys\?limit=1$/.exec(url);
  if (match?.[1]) {
    if (refused === match[1]) return Promise.reject(new Error("deploys are unreadable"));
    const items = deploysByStack[match[1]] ?? [];
    return Promise.resolve({ items, total: items.length, last_healthy: null });
  }
  throw new Error(`unexpected GET ${url}`);
};

const renderScreen = () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <DeploysScreen />
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  jest.mocked(api.get).mockReset().mockImplementation(mockGet);
  mockPush.mockReset();
  catalog = [];
  refused = undefined;
});

describe("DeploysScreen", () => {
  test("a stack to look at says why, and one never deployed says that", async () => {
    await renderScreen();

    expect(await screen.findByRole("button", { name: /^api, hetzner-1, Deploy failed · 2, / })).toBeTruthy();
    expect(screen.getByRole("button", { name: "worker, hetzner-2, No deploys" })).toBeTruthy();
    expect(screen.getByRole("tab", { name: "Failing, 1" })).toBeTruthy();
  });

  test("a stack whose services are down needs a look even though it never failed a deploy", async () => {
    catalog = [{ id: "s-2", health: "down" }];
    await renderScreen();

    expect(await screen.findByRole("button", { name: "worker, hetzner-2, Down" })).toBeTruthy();
    await userEvent.press(screen.getByRole("tab", { name: "Deploying, 0" }));

    expect(screen.getByText("Nothing is deploying")).toBeTruthy();
    expect(screen.queryByText("worker")).toBeNull();
  });

  test("a stack whose deploys can't be read is listed as unread, beside the ones that can", async () => {
    refused = "s-2";
    await renderScreen();

    expect(await screen.findByRole("button", { name: "worker, hetzner-2, Its last deploy could not be read" })).toBeTruthy();
    expect(screen.getByText("api")).toBeTruthy();
  });
});
