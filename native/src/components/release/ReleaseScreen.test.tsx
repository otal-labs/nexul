import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen } from "@testing-library/react-native";

import { api } from "@/api/client";
import { ReleaseScreen } from "@/components/release/ReleaseScreen";
import { dispatch } from "@/hooks/useLiveEvents";
import type { ReleaseEntry } from "@/models/Release";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));
jest.mock("expo-router", () => ({
  Stack: { Screen: () => null },
  useRouter: () => ({ push: jest.fn(), replace: jest.fn() }),
  useLocalSearchParams: () => ({ id: "r-1" }),
}));

const release = { id: "r-1", project_id: "p-1", name: "Winter", date: "2026-12-18", state: "planned", archived: false };
const entry = (id: string, number: number, title: string): ReleaseEntry => ({ id, project_id: "p-1", number, title, developer: "alice", pull_requests: [] });

let entries: ReleaseEntry[];
let current: typeof release;
let client: QueryClient;

const ticketReads = () => jest.mocked(api.get).mock.calls.filter(([url]) => url.startsWith("/api/releases/r-1/tickets")).length;
const frame = (topic: string, payload: unknown) => act(async () => dispatch(client)({ topic, type: "event", payload } as never));
const ticketFrame = (id: string) => ({ ticket: { id, project_id: "p-1" } });

const renderScreen = async () => {
  jest.mocked(api.get).mockImplementation((url: string) => {
    if (url === "/api/workspaces") return Promise.resolve([{ id: "ws-1", name: "Acme" }]);
    if (url.startsWith("/api/projects?")) return Promise.resolve([{ id: "p-1", name: "Acme Shop", prefix: "ACME" }]);
    if (url === "/api/releases/r-1") return Promise.resolve(current);
    if (url.startsWith("/api/releases/r-1/tickets")) return Promise.resolve({ items: entries, total: entries.length });
    return Promise.reject(new Error(`unexpected ${url}`));
  });
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await render(
    <QueryClientProvider client={client}>
      <ReleaseScreen />
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  jest.mocked(api.get).mockReset();
  entries = [entry("t-1", 1, "Saved cards")];
  current = release;
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

describe("ReleaseScreen", () => {
  test("a ticket joining the open release shows without a pull, and a rename of the release alone leaves its list alone", async () => {
    await renderScreen();
    expect(await screen.findByText("ACME-1")).toBeTruthy();
    const before = ticketReads();

    current = { ...release, name: "Winter sale" };
    await frame("release.updated", { release: current });
    expect(await screen.findByText("Winter sale")).toBeTruthy();
    expect(ticketReads()).toBe(before);

    entries = [...entries, entry("t-2", 2, "Gift cards")];
    await frame("release.updated", { release, ticket_id: "t-2" });
    expect(await screen.findByText("Gift cards")).toBeTruthy();
    expect(screen.getByText("Tickets 2")).toBeTruthy();
  });

  test("a change to a ticket refetches only a list that holds it", async () => {
    await renderScreen();
    expect(await screen.findByText("Saved cards")).toBeTruthy();
    const before = ticketReads();

    await frame("ticket.updated", ticketFrame("t-9"));
    expect(ticketReads()).toBe(before);

    entries = [entry("t-1", 1, "Saved cards first")];
    await frame("ticket.updated", ticketFrame("t-1"));
    expect(await screen.findByText("Saved cards first")).toBeTruthy();
  });
});
