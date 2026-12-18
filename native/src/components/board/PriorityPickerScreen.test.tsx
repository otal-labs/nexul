import { QueryClient, QueryClientProvider, notifyManager } from "@tanstack/react-query";
import { render, screen, userEvent } from "@testing-library/react-native";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { PriorityPickerScreen } from "@/components/board/PriorityPickerScreen";
import { getTicketKey } from "@/hooks/TicketHooks";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), patch: jest.fn() } }));

const mockBack = jest.fn();
jest.mock("expo-router", () => ({
  useRouter: () => ({ back: mockBack }),
  useLocalSearchParams: () => ({ ticketId: "t-1" }),
}));

notifyManager.setScheduler((callback) => callback());

const ticket = { id: "t-1", project_id: "p-1", number: 12, title: "Fix login", priority: "high", updated_at: "2026-12-01T00:00:00Z" };

const renderPicker = async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await render(
    <QueryClientProvider client={client}>
      <PriorityPickerScreen />
    </QueryClientProvider>,
  );
  await screen.findByRole("radio", { name: "High" });
  return client;
};

beforeEach(() => {
  mockBack.mockReset();
  jest.mocked(api.patch).mockReset();
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/tickets/t-1") return ticket;
    if (url.startsWith("/api/projects/")) return { id: "p-1", name: "Nexul", prefix: "NEX" };
    throw new Error(`unexpected GET ${url}`);
  });
});

describe("PriorityPickerScreen", () => {
  test("a refused change keeps the sheet open with the server's reason", async () => {
    jest.mocked(api.patch).mockRejectedValue(new ApiError(403, { message: "Your role can't set a ticket's priority" }, "PATCH failed: 403"));
    await renderPicker();

    await userEvent.setup().press(screen.getByRole("radio", { name: "Urgent" }));

    expect(await screen.findByText(/Your role can't set a ticket's priority/)).toBeTruthy();
    expect(mockBack).not.toHaveBeenCalled();
  });

  test("No priority clears it with an empty value and the ticket's screen takes the answer", async () => {
    jest.mocked(api.patch).mockResolvedValue({ ...ticket, priority: "", updated_at: "2026-12-02T00:00:00Z" });
    const client = await renderPicker();

    await userEvent.setup().press(screen.getByRole("radio", { name: "No priority" }));

    expect(api.patch).toHaveBeenCalledWith("/api/tickets/t-1/priority", { priority: "" });
    expect(mockBack).toHaveBeenCalled();
    expect(client.getQueryData<{ priority: string }>([getTicketKey, "t-1", ""])?.priority).toBe("");
  });

  test("picking the level it already has closes without a request", async () => {
    await renderPicker();

    await userEvent.setup().press(screen.getByRole("radio", { name: "High" }));

    expect(api.patch).not.toHaveBeenCalled();
    expect(mockBack).toHaveBeenCalled();
  });
});
