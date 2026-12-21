import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, userEvent } from "@testing-library/react-native";

import { api } from "@/api/client";
import { ProjectReposScreen } from "@/components/secrets/ProjectReposScreen";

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

const serve = (scans: object[]) =>
  jest.mocked(api.get).mockImplementation(async (url: string) => {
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

beforeEach(() => mockPush.mockReset());

test("without the right to see findings the server sends no count, so a scanned repository shows only that it is on and opens nothing", async () => {
  serve([{ project_id: "p-1", owner: "acme", repo: "api", enabled: true, skipped: 0 }]);
  await renderScreen();

  expect(await screen.findByText("Scan on")).toBeTruthy();
  expect(screen.getByText("Scan off")).toBeTruthy();
  expect(screen.queryByRole("button")).toBeNull();
});

test("a findings holder sees each repository's open count, kept after the scan is turned off, and opens its findings", async () => {
  serve([{ project_id: "p-1", owner: "acme", repo: "api", enabled: false, skipped: 0, open: 2 }]);
  await renderScreen();

  await userEvent.setup().press(await screen.findByRole("button", { name: "acme/api, 2 open" }));

  expect(mockPush).toHaveBeenCalledWith({ pathname: "/board/findings/[projectId]", params: { projectId: "p-1", owner: "acme", repo: "api" } });
});
