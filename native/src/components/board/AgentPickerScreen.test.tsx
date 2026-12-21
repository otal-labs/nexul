import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, userEvent } from "@testing-library/react-native";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { AgentPickerScreen } from "@/components/board/AgentPickerScreen";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn() } }));

const mockBack = jest.fn();
jest.mock("expo-router", () => ({
  useRouter: () => ({ back: mockBack }),
  useLocalSearchParams: () => ({ ticketId: "t-1" }),
}));

let queue: object[] = [];

const renderSheet = () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <AgentPickerScreen />
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  queue = [];
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  mockBack.mockReset();
  jest.mocked(api.post).mockReset();
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/me") return { role_name: "Developer", permissions: ["plays:run", "autoplays:write"], show_locked_actions: false };
    if (url.startsWith("/api/auth/me")) return { user: { id: "u-1", login: "alice" } };
    if (url.startsWith("/api/tickets/t-1")) return { id: "t-1", project_id: "p-1", number: 3, title: "Fix login" };
    if (url === "/api/projects/p-1") return { id: "p-1", prefix: "ACME", name: "Acme App" };
    if (url.startsWith("/api/workspaces/ws-1/plays/applicable")) return [{ id: "pl-1", label: "Implement" }, { id: "pl-2", label: "Review" }];
    if (url.startsWith("/api/plays/queue?")) return { items: queue };
    throw new Error(`unexpected GET ${url}`);
  });
});

describe("AgentPickerScreen", () => {
  test("a refused assignment shows the server's reason and keeps the sheet open", async () => {
    jest.mocked(api.post).mockRejectedValue(new ApiError(409, { message: "pair a computer to run plays on" }, "POST failed: 409"));
    await renderSheet();

    await userEvent.setup().press(await screen.findByRole("radio", { name: "Implement" }));

    expect(await screen.findByText(/pair a computer/)).toBeTruthy();
    expect(mockBack).not.toHaveBeenCalled();
  });

  test("picking a play assigns it to the ticket", async () => {
    jest.mocked(api.post).mockResolvedValue({ id: "q-1", play_id: "pl-2", target_type: "ticket", target_id: "t-1", project_id: "p-1", status: "queued" });
    await renderSheet();

    await userEvent.setup().press(await screen.findByRole("radio", { name: "Review" }));

    expect(api.post).toHaveBeenCalledWith("/api/plays/pl-2/assign", { ticket_id: "t-1" });
    expect(mockBack).toHaveBeenCalled();
  });

  test("with someone else's play acting, there is no No agent to take it back", async () => {
    queue = [{ id: "q-other", play_id: "pl-2", status: "queued", moment: "ticket.assigned", person_id: "u-2" }];
    await renderSheet();

    expect(await screen.findByRole("radio", { name: "Implement" })).toBeTruthy();
    expect(screen.queryByRole("radio", { name: "No agent" })).toBeNull();
    expect(screen.queryByRole("radio", { checked: true })).toBeNull();
  });

  test("No agent takes back only the viewer's own waiting assignment", async () => {
    queue = [
      { id: "q-other", play_id: "pl-2", status: "queued", moment: "ticket.assigned", person_id: "u-2" },
      { id: "q-mine", play_id: "pl-1", status: "queued", moment: "ticket.assigned", person_id: "u-1" },
    ];
    jest.mocked(api.post).mockResolvedValue({ id: "q-mine", play_id: "pl-1", target_type: "ticket", target_id: "t-1", project_id: "p-1", status: "cancelled" });
    await renderSheet();
    expect(await screen.findByRole("radio", { name: "Implement", checked: true })).toBeTruthy();

    await userEvent.setup().press(screen.getByRole("radio", { name: "No agent" }));

    expect(api.post).toHaveBeenCalledWith("/api/plays/queue/q-mine/cancel");
  });
});
