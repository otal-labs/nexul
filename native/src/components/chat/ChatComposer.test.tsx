import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen } from "@testing-library/react-native";

import { api } from "@/api/client";
import { ChatComposer } from "@/components/chat/ChatComposer";
import { useAgentComputerStore } from "@/stores/agentComputerStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn() } }));

const mockPush = jest.fn();
jest.mock("expo-router", () => ({ useRouter: () => ({ push: mockPush }) }));

const post = jest.mocked(api.post);
const get = jest.mocked(api.get);

const computer = (id: string, name: string, position: number) => ({
  id, name, position, running: 0, runs_at_once: 1, token_expires_at: "2099-01-01T00:00:00Z",
  runner: { connected: true, last_seen: "2026-10-10T12:00:00Z" },
});

const renderComposer = async () => {
  // A sent message's mutation would otherwise hold a five-minute cache timer open after the test.
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 }, mutations: { retry: false, gcTime: 0 } } });
  await render(
    <QueryClientProvider client={client}>
      <ChatComposer conversationId="c-1" />
    </QueryClientProvider>,
  );
  await act(async () => fireEvent.changeText(screen.getByLabelText("Message"), "@Agent after that"));
};

describe("ChatComposer", () => {
  beforeEach(() => {
    post.mockReset().mockResolvedValue({ id: "m-1", conversation_id: "c-1" });
    get.mockReset().mockResolvedValue({ computers: [] });
    mockPush.mockReset();
    useAgentComputerStore.setState({ picks: {} });
  });

  test("Send steers the message into the Agent's turn under way", async () => {
    await renderComposer();
    await act(async () => fireEvent.press(screen.getByRole("button", { name: "Send" })));
    expect(post).toHaveBeenCalledWith("/api/chat/conversations/c-1/messages", { body: "@Agent after that" });
  });

  test.each([
    ["holding Send", () => fireEvent(screen.getByRole("button", { name: "Send" }), "longPress")],
    ["its accessibility action", () => fireEvent(screen.getByRole("button", { name: "Send" }), "accessibilityAction", { nativeEvent: { actionName: "longpress" } })],
  ])("%s queues it behind the Agent's turn", async (_name, act_) => {
    await renderComposer();
    await act(async () => act_());
    expect(post).toHaveBeenCalledWith("/api/chat/conversations/c-1/messages", { body: "@Agent after that", queue: true });
  });

  test("with one computer there is nothing to pick", async () => {
    get.mockResolvedValue({ computers: [computer("c-desk", "desk", 0)] });
    await renderComposer();
    expect(screen.queryByRole("button", { name: /@Agent runs on/ })).toBeNull();
  });

  test("the computer button opens the pick for this conversation", async () => {
    get.mockResolvedValue({ computers: [computer("c-desk", "desk", 0), computer("c-laptop", "laptop", 1)] });
    await renderComposer();
    await act(async () => fireEvent.press(await screen.findByRole("button", { name: "@Agent runs on your run order" })));
    expect(mockPush).toHaveBeenCalledWith({ pathname: "/chat/agent-computer", params: { conversationId: "c-1" } });
  });

  test("a picked computer names itself and goes with the post", async () => {
    useAgentComputerStore.setState({ picks: { "c-1": "c-laptop" } });
    get.mockResolvedValue({ computers: [computer("c-desk", "desk", 0), computer("c-laptop", "laptop", 1)] });
    await renderComposer();
    expect(await screen.findByRole("button", { name: "@Agent runs on laptop" })).toBeTruthy();
    await act(async () => fireEvent.press(screen.getByRole("button", { name: "Send" })));
    expect(post).toHaveBeenCalledWith("/api/chat/conversations/c-1/messages", { body: "@Agent after that", computer_id: "c-laptop" });
  });
});
