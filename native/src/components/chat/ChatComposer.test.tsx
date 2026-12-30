import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react-native";

import { api } from "@/api/client";
import { ChatComposer } from "@/components/chat/ChatComposer";
import { useAgentComputerStore } from "@/stores/agentComputerStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn() } }));

const mockPush = jest.fn();
jest.mock("expo-router", () => ({ useRouter: () => ({ push: mockPush }) }));

const post = jest.mocked(api.post);
const get = jest.mocked(api.get);

const computer = (id: string, name: string, position: number) => ({
  id, name, position, running: 0, runs_at_once: 1, token_expires_at: "2099-01-01T00:00:00Z",
  runner: { connected: true, last_seen: "2026-10-10T12:00:00Z" },
});

let computers: ReturnType<typeof computer>[];
let conversation: { id: string; kind: string; ticket_id?: string };

const plays = [
  { id: "p-1", label: "Fix with AI", description: "Fixes the ticket.", type: "ticket", can_run: true },
  { id: "p-2", label: "Review with AI", description: "", type: "ticket", can_run: true },
];

const respond = async (url: string) => {
  if (url === "/api/pairing/computers") return { computers };
  if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
  if (url.startsWith("/api/chat/conversations?")) return [conversation];
  if (url === "/api/tickets/t-1") return { id: "t-1", project_id: "pr-1", title: "Fix the login redirect" };
  if (url === "/api/workspaces/ws-1/plays/applicable?project_id=pr-1&type=ticket&stage=any") return plays;
  throw new Error(`unexpected GET ${url}`);
};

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
    computers = [];
    conversation = { id: "c-1", kind: "channel" };
    get.mockReset().mockImplementation(respond);
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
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
    computers = [computer("c-desk", "desk", 0)];
    await renderComposer();
    expect(screen.queryByRole("button", { name: /@Agent runs on/ })).toBeNull();
  });

  test("the computer button opens the pick for this conversation", async () => {
    computers = [computer("c-desk", "desk", 0), computer("c-laptop", "laptop", 1)];
    await renderComposer();
    await act(async () => fireEvent.press(await screen.findByRole("button", { name: "@Agent runs on your run order" })));
    expect(mockPush).toHaveBeenCalledWith({ pathname: "/chat/agent-computer", params: { conversationId: "c-1" } });
  });

  test("a picked computer names itself and goes with the post", async () => {
    useAgentComputerStore.setState({ picks: { "c-1": "c-laptop" } });
    computers = [computer("c-desk", "desk", 0), computer("c-laptop", "laptop", 1)];
    await renderComposer();
    expect(await screen.findByRole("button", { name: "@Agent runs on laptop" })).toBeTruthy();
    await act(async () => fireEvent.press(screen.getByRole("button", { name: "Send" })));
    expect(post).toHaveBeenCalledWith("/api/chat/conversations/c-1/messages", { body: "@Agent after that", computer_id: "c-laptop" });
  });

  test("in a ticket's thread, @Agent lists the ticket plays the viewer may run, narrowed as they type, and a pick inserts its name", async () => {
    conversation = { id: "c-1", kind: "ticket_thread", ticket_id: "t-1" };
    await renderComposer();
    const field = screen.getByLabelText("Message");

    await act(async () => fireEvent.changeText(field, "@Agent "));
    expect(await screen.findByRole("button", { name: "Start Fix with AI" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Start Review with AI" })).toBeTruthy();

    await act(async () => fireEvent.changeText(field, "@Agent fi"));
    expect(screen.queryByRole("button", { name: "Start Review with AI" })).toBeNull();
    await act(async () => fireEvent.press(screen.getByRole("button", { name: "Start Fix with AI" })));

    expect(field.props.value).toBe("@Agent Fix with AI ");
    expect(screen.queryByLabelText("Plays to start")).toBeNull();
  });

  test("eight plays scroll in a capped list above the field, which stays in place with its Send", async () => {
    conversation = { id: "c-1", kind: "ticket_thread", ticket_id: "t-1" };
    plays.push(...["Audit", "Classify", "Decide", "Heal", "Plan", "Split"].map((label, i) => ({ id: `p-x${i}`, label: `${label} with AI`, description: "Long text.", type: "ticket", can_run: true })));
    await renderComposer();

    await act(async () => fireEvent.changeText(screen.getByLabelText("Message"), "@Agent "));
    const list = await screen.findByLabelText("Plays to start");

    expect(screen.getAllByRole("button", { name: /^Start / })).toHaveLength(8);
    expect(list.props.keyboardShouldPersistTaps).toBe("handled");
    expect(screen.queryByText("Long text.")).toBeNull();
    expect(screen.getByLabelText("Message")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Send" })).toBeTruthy();
    plays.splice(2);
  });

  test("a pick mid-message puts the caret after the inserted name", async () => {
    conversation = { id: "c-1", kind: "ticket_thread", ticket_id: "t-1" };
    await renderComposer();
    const field = screen.getByLabelText("Message");
    await act(async () => fireEvent.changeText(field, "@Agent fi please"));
    await act(async () => fireEvent(field, "selectionChange", { nativeEvent: { selection: { start: 9, end: 9 } } }));

    await act(async () => fireEvent.press(await screen.findByRole("button", { name: "Start Fix with AI" })));

    expect(field.props.value).toBe("@Agent Fix with AI please");
    expect(field.props.selection).toEqual({ start: 19, end: 19 });
  });

  test("Ask the Agent puts @Agent where the caret stands, apart from the word before it", async () => {
    await renderComposer();
    const field = screen.getByLabelText("Message");
    await act(async () => fireEvent.changeText(field, "Look here please"));
    await act(async () => fireEvent(field, "selectionChange", { nativeEvent: { selection: { start: 9, end: 9 } } }));

    await act(async () => fireEvent.press(screen.getByRole("button", { name: "Ask the Agent" })));

    expect(field.props.value).toBe("Look here @Agent please");
    expect(field.props.selection).toEqual({ start: 17, end: 17 });
  });

  test("outside a ticket's thread @Agent offers no plays and fetches none", async () => {
    await renderComposer();
    await act(async () => fireEvent.changeText(screen.getByLabelText("Message"), "@Agent "));

    await waitFor(() => expect(get.mock.calls.map(([url]) => url).some((url) => url.startsWith("/api/chat/conversations?"))).toBe(true));
    expect(get.mock.calls.map(([url]) => url).some((url) => url.includes("/plays/applicable"))).toBe(false);
    expect(screen.queryByLabelText("Plays to start")).toBeNull();
  });
});
