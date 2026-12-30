import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, userEvent } from "@testing-library/react-native";

import { api } from "@/api/client";
import { ProjectReposScreen } from "@/components/secrets/ProjectReposScreen";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));
jest.mock("@/components/project/ProjectRevokedGate", () => ({ ProjectRevokedGate: ({ children }: { children: unknown }) => children }));

const mockPush = jest.fn();
jest.mock("expo-router", () => ({
  Stack: { Screen: () => null },
  useRouter: () => ({ push: mockPush }),
  useLocalSearchParams: () => ({ projectId: "p-1" }),
}));

const repos = [
  { owner: "acme", name: "api", full_name: "acme/api" },
  { owner: "acme", name: "web", full_name: "acme/web" },
];

const serve = (scans: object[], permissions = ["projects:read", "repositories:read"]) =>
  jest.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/me") return { role_name: "Member", permissions, show_locked_actions: false };
    if (url === "/api/projects/p-1") return { id: "p-1", prefix: "ACME", name: "Acme App" };
    if (url === "/api/projects/p-1/repos") return repos;
    if (url === "/api/projects/p-1/secret-scans") return scans;
    throw new Error(`unexpected ${url}`);
  });

const renderScreen = () =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <ProjectReposScreen />
    </QueryClientProvider>,
  );

beforeEach(() => {
  mockPush.mockReset();
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

test("without the right to read repositories the rows show no scan state, not that every scan is off", async () => {
  serve([], ["projects:read"]);
  await renderScreen();

  expect(await screen.findByText("acme/api")).toBeTruthy();
  expect(screen.queryByText("Scan off")).toBeNull();
});

test("without the right to see findings the server sends no count, so a scanned repository shows only that it is on and opens nothing", async () => {
  serve([{ project_id: "p-1", owner: "acme", repo: "api", enabled: true, skipped: 0 }]);
  await renderScreen();

  expect(await screen.findByText("Scan on")).toBeTruthy();
  expect(screen.getByText("Scan off")).toBeTruthy();
  expect(screen.queryByRole("button", { name: /acme/ })).toBeNull();
});

test("a findings holder sees each repository's open count, kept after the scan is turned off, and opens its findings", async () => {
  serve([{ project_id: "p-1", owner: "acme", repo: "api", enabled: false, skipped: 0, open: 2 }]);
  await renderScreen();

  await userEvent.setup().press(await screen.findByRole("button", { name: "acme/api, 2 open" }));

  expect(mockPush).toHaveBeenCalledWith({ pathname: "/board/findings/[projectId]", params: { projectId: "p-1", owner: "acme", repo: "api" } });
});
