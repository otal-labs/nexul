import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react-native";

import { api } from "@/api/client";
import { ShippedDigestScreen } from "@/components/shipped/ShippedDigestScreen";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));
jest.mock("expo-router", () => ({
  Stack: { Screen: () => null },
  useRouter: () => ({ push: jest.fn() }),
  useLocalSearchParams: () => ({ notice: "n-9" }),
}));

const notice = {
  id: "n-9",
  user_id: "u1",
  workspace_id: "ws-1",
  kind: "shipped.digest",
  subject_type: "shipped",
  subject_id: "p-1",
  subject_title: "1 ticket shipped in Acme Shop",
  read: false,
  created_at: "2026-12-15T00:00:00Z",
};

const week = {
  project_id: "p-1",
  since: "2026-12-08T00:00:00Z",
  until: "2026-12-15T00:00:00Z",
  tickets: [{ id: "t-1", key: "ACME-1", number: 1, title: "Checkout keeps the cart", shipped_at: "2026-12-10T09:00:00Z", pull_requests: [] }],
  tickets_total: 1,
  deploys: [],
  deploys_total: 0,
};

const mockServer = (notices: (typeof notice)[]) =>
  jest.mocked(api.get).mockImplementation((url: string) => {
    if (url.startsWith("/api/notifications")) return Promise.resolve(notices);
    if (url.includes("/shipped?")) return Promise.resolve(week);
    if (url === "/api/workspaces") return Promise.resolve([{ id: "ws-1", name: "Acme" }]);
    if (url.startsWith("/api/projects")) return Promise.resolve([]);
    return Promise.resolve({ roles: [] });
  });

const renderScreen = () =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <ShippedDigestScreen />
    </QueryClientProvider>,
  );

beforeEach(() => {
  jest.mocked(api.get).mockReset();
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

describe("ShippedDigestScreen", () => {
  test("a link naming a notice that isn't the viewer's reads no project's week", async () => {
    mockServer([]);
    await renderScreen();

    expect(await screen.findByText("This digest isn't in your inbox.")).toBeTruthy();
    expect(jest.mocked(api.get).mock.calls.some(([url]) => url.includes("/shipped"))).toBe(false);
  });

  test("a digest reads its project's seven days up to the notice's date", async () => {
    mockServer([notice]);
    await renderScreen();

    expect(await screen.findByText("Checkout keeps the cart")).toBeTruthy();
    expect(api.get).toHaveBeenCalledWith(
      `/api/projects/p-1/shipped?since=${encodeURIComponent("2026-12-08T00:00:00.000Z")}&until=${encodeURIComponent("2026-12-15T00:00:00Z")}`,
    );
  });
});
