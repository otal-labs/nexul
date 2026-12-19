import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, userEvent } from "@testing-library/react-native";

import { api } from "@/api/client";
import { ViewPickerScreen } from "@/components/board/ViewPickerScreen";
import { useBoardStore } from "@/stores/boardStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));

const mockBack = jest.fn();
jest.mock("expo-router", () => ({ useRouter: () => ({ back: mockBack }) }));

jest.mock("expo-sqlite/kv-store", () => ({
  __esModule: true,
  default: { getItemSync: () => null, setItemSync: jest.fn(), removeItemSync: jest.fn() },
}));

const none = { category_id: null, status_ids: [], labels: [], type_id: "", developers: [], unblocked: false, search: "", priorities: [] };
const views = [
  { id: "v-mine", project_id: "p-1", name: "My bugs", filter: { ...none, search: "login" }, mine: true, shared: false },
  { id: "v-team", project_id: "p-1", name: "Team todo", filter: { ...none, status_ids: ["st-todo", "st-doing"] }, mine: false, shared: true },
];
const tickets = [
  { id: "t-1", project_id: "p-1", title: "Fix login", status: "st-todo", number: 12, developer: "", tester: "", labels: null },
  { id: "t-2", project_id: "p-1", title: "Add board", status: "st-doing", number: 13, developer: "", tester: "", labels: null },
  { id: "t-3", project_id: "p-1", title: "Ship it", status: "st-done", number: 14, developer: "", tester: "", labels: null },
];

beforeEach(() => {
  mockBack.mockReset();
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  useBoardStore.setState({ selectedProjectId: "p-1", views: { "p-1": "v-mine" } });
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/workspaces") return [{ id: "ws-1" }];
    if (url.startsWith("/api/projects")) return [{ id: "p-1", name: "Acme", prefix: "ACME" }];
    if (url.startsWith("/api/ticket-views?project_id=p-1")) return views;
    if (url.startsWith("/api/tickets")) return tickets;
    throw new Error(`unexpected GET ${url}`);
  });
});

const renderPicker = () =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <ViewPickerScreen />
    </QueryClientProvider>,
  );

describe("ViewPickerScreen", () => {
  test("lists the person's views and the shared ones with their counts, and opening one applies it to the board", async () => {
    await renderPicker();

    expect(await screen.findByText("Yours")).toBeTruthy();
    expect(screen.getByText("Shared with the project")).toBeTruthy();
    expect((await screen.findByRole("radio", { name: "My bugs 1" })).props.accessibilityState.checked).toBe(true);

    await userEvent.setup().press(screen.getByRole("radio", { name: "Team todo 2" }));

    expect(useBoardStore.getState().views).toEqual({ "p-1": "v-team" });
    expect(mockBack).toHaveBeenCalled();
  });

  test("All tickets closes the open view", async () => {
    await renderPicker();

    await userEvent.setup().press(await screen.findByRole("radio", { name: "All tickets 3" }));

    expect(useBoardStore.getState().views).toEqual({});
  });
});
