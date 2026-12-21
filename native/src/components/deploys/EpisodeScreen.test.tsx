import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, userEvent, waitFor } from "@testing-library/react-native";

import { api } from "@/api/client";
import { EpisodeScreen } from "@/components/deploys/EpisodeScreen";
import { dispatch } from "@/hooks/useLiveEvents";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));

const mockPush = jest.fn();
jest.mock("expo-router", () => ({
  Stack: { Screen: () => null },
  useRouter: () => ({ push: mockPush }),
  useLocalSearchParams: () => ({ id: "s-1", episodeId: "out-1" }),
}));

const outage = { id: "out-1", stack_id: "s-1", service: "web", container: "shop-web-1", started_at: "2026-09-29T10:00:00Z", exit_code: 137, oom: true, restart_count: 0 };
const firstPage = {
  episode: { kind: "outage", outage },
  stack_id: "s-1",
  stack_name: "shop",
  ticket: { id: "t-1", key: "ACME-9", title: "web is down", done: false, created_at: "2026-09-29T10:01:00Z" },
  suspect: { id: "d-1", stack_id: "s-1", image: "shop:abc1234", status: "healthy", created_at: "2026-09-29T09:00:00Z", updated_at: "2026-09-29T09:01:00Z" },
  lines: [{ at: "2026-09-29T10:05:00Z", kind: "run", id: "r-1", title: "Diagnose", status: "done" }],
  before: "cursor-1",
  partial: false,
};
const olderPage = { ...firstPage, lines: [{ at: "2026-09-29T10:00:00Z", kind: "opened", id: "out-1", title: "web went down" }], before: undefined };

let client: QueryClient;

const episodeReads = () => jest.mocked(api.get).mock.calls.filter(([url]) => url.startsWith("/api/stacks/s-1/episodes/out-1")).length;

beforeEach(() => {
  mockPush.mockReset();
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  jest.mocked(api.get).mockReset().mockImplementation((url: string) => {
    if (url === "/api/stacks/s-1/episodes/out-1?before=cursor-1") return Promise.resolve(olderPage);
    if (url === "/api/stacks/s-1/episodes/out-1") return Promise.resolve(firstPage);
    if (url === "/api/workspaces") return Promise.resolve([{ id: "ws-1", name: "Acme" }]);
    return Promise.resolve({ people: [] });
  });
});

const renderScreen = () => {
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <EpisodeScreen />
    </QueryClientProvider>,
  );
};

test("the state, the ticket and the deploy before it read at a glance, and each opens", async () => {
  await renderScreen();
  expect(await screen.findByText("web is down")).toBeTruthy();
  expect(screen.getByText(/^Open for /)).toBeTruthy();
  expect(screen.getByText("exit 137 · out of memory")).toBeTruthy();

  await userEvent.press(screen.getByRole("link", { name: "Ticket ACME-9" }));
  await userEvent.press(screen.getByRole("link", { name: "Deploy abc1234" }));

  expect(mockPush.mock.calls).toEqual([["/board/ticket/t-1"], ["/deploys/deploy/d-1"]]);
});

test("older lines load only when asked for, from the page's cursor", async () => {
  await renderScreen();
  expect(await screen.findByText("Diagnose run")).toBeTruthy();
  expect(screen.queryByText("web went down")).toBeNull();

  await userEvent.press(screen.getByRole("button", { name: "Show older" }));

  expect(await screen.findByText("web went down")).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Show older" })).toBeNull();
});

test("a frame for this outage rereads the page and one for another outage does not", async () => {
  await renderScreen();
  await screen.findByText("web is down");
  const before = episodeReads();
  const frame = { stack_id: "s-1", stack_name: "shop", service: "web", container: "shop-web-1", machine: "m-1", exit_code: 0, oom: false, restart_count: 0, started_at: outage.started_at };

  await act(async () => dispatch(client)({ topic: "service.container_recovered", type: "direct", payload: { ...frame, outage_id: "out-2" } }));
  await act(async () => dispatch(client)({ topic: "service.container_recovered", type: "direct", payload: { ...frame, outage_id: "out-1" } }));

  await waitFor(() => expect(episodeReads()).toBe(before + 1));
});
