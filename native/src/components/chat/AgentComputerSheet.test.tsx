import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen } from "@testing-library/react-native";

import { api } from "@/api/client";
import { AgentComputerSheet } from "@/components/chat/AgentComputerSheet";
import { useAgentComputerStore } from "@/stores/agentComputerStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));

const mockBack = jest.fn();
jest.mock("expo-router", () => ({ useRouter: () => ({ back: mockBack }), useLocalSearchParams: () => ({ conversationId: "c-1" }) }));

const get = jest.mocked(api.get);

const renderSheet = async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } });
  await render(
    <QueryClientProvider client={client}>
      <AgentComputerSheet />
    </QueryClientProvider>,
  );
};

describe("AgentComputerSheet", () => {
  beforeEach(() => {
    mockBack.mockReset();
    useAgentComputerStore.setState({ picks: {} });
    get.mockReset().mockResolvedValue({
      computers: [
        { id: "c-desk", name: "desk", position: 0, running: 0, runs_at_once: 1, token_expires_at: "2099-01-01T00:00:00Z", runner: { connected: true, last_seen: "2026-10-10T12:00:00Z" } },
        { id: "c-laptop", name: "laptop", position: 1, running: 0, runs_at_once: 1, runner: { connected: false, last_seen: "2026-10-10T12:00:00Z" } },
      ],
    });
  });

  test("picking a computer pins this conversation's turns to it, and Run order takes it back", async () => {
    await renderSheet();
    expect(await screen.findByText(/^Offline · seen/)).toBeTruthy();

    await act(async () => fireEvent.press(screen.getByRole("radio", { name: /laptop/ })));
    expect(useAgentComputerStore.getState().picks).toEqual({ "c-1": "c-laptop" });
    expect(mockBack).toHaveBeenCalledTimes(1);

    await act(async () => fireEvent.press(screen.getByRole("radio", { name: /Run order/ })));
    expect(useAgentComputerStore.getState().picks).toEqual({});
  });
});
