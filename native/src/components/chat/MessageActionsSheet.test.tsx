import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, userEvent, waitFor } from "@testing-library/react-native";

import { api } from "@/api/client";
import { MessageActionsSheet } from "@/components/chat/MessageActionsSheet";
import { getMeKey } from "@/hooks/AuthHooks";
import { getChatMessagesKey } from "@/hooks/ChatHooks";
import { dispatch } from "@/hooks/useLiveEvents";
import type { Message } from "@/models/Chat";
import { useMessageEditStore } from "@/stores/messageEditStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), delete: jest.fn() } }));

const mockBack = jest.fn();
const mockPush = jest.fn();
const mockReplace = jest.fn();
const mockParams: { current: Record<string, string> } = { current: {} };
jest.mock("expo-router", () => ({
  useRouter: () => ({ back: mockBack, push: mockPush, replace: mockReplace }),
  useLocalSearchParams: () => mockParams.current,
}));

const mine: Message = {
  id: "m2",
  conversation_id: "c1",
  author_id: "me",
  author_kind: "user",
  body: "ship it frday",
  mentions: null,
  created_at: "2026-09-28T10:02:00Z",
  updated_at: "2026-09-28T10:02:00Z",
};

let permissions: string[];

const theirs: Message = { ...mine, id: "m3", author_id: "alice", body: "login times out after a minute" };

const renderSheet = async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity } } });
  client.setQueryData([getChatMessagesKey, "c1"], [mine, theirs]);
  client.setQueryData([getMeKey], { user: { id: "me" } });
  await render(
    <QueryClientProvider client={client}>
      <MessageActionsSheet />
    </QueryClientProvider>,
  );
  return client;
};

beforeEach(() => {
  mockBack.mockReset();
  jest.mocked(api.delete).mockReset();
  mockPush.mockReset();
  mockReplace.mockReset();
  permissions = ["tickets:write"];
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/auth/me") return { user: { id: "me" } };
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/me") return { role_name: "Developer", permissions, show_locked_actions: false };
    if (url.startsWith("/api/projects?")) return [{ id: "p-1", name: "Acme App", prefix: "ACME" }];
    return [mine, theirs];
  });
  mockParams.current = { conversationId: "c1", messageId: "m2" };
  useMessageEditStore.getState().stop();
});

describe("MessageActionsSheet", () => {
  test("Delete asks first, naming the message, and a refused delete shows why and keeps the message", async () => {
    jest.mocked(api.delete).mockRejectedValue(new Error("only the author may delete this message"));
    const client = await renderSheet();

    await userEvent.setup().press(screen.getByRole("button", { name: "Delete" }));
    expect(screen.getByText("Delete this message?")).toBeTruthy();
    expect(screen.getByText("ship it frday")).toBeTruthy();
    expect(screen.getByText(/cannot be brought back/)).toBeTruthy();
    await userEvent.setup().press(screen.getByRole("button", { name: "Delete message" }));

    expect(await screen.findByText("only the author may delete this message")).toBeTruthy();
    expect(mockBack).not.toHaveBeenCalled();
    expect(client.getQueryData<Message[]>([getChatMessagesKey, "c1"])?.[0]?.deleted_at).toBeUndefined();
  });

  test("confirming deletes the message, takes it out of the thread and dismisses", async () => {
    jest.mocked(api.delete).mockResolvedValue(null);
    mockParams.current = { conversationId: "c1", messageId: "m2", mode: "delete" };
    const client = await renderSheet();

    await userEvent.setup().press(screen.getByRole("button", { name: "Delete message" }));

    expect(api.delete).toHaveBeenCalledWith("/api/chat/messages/m2");
    expect(client.getQueryData<Message[]>([getChatMessagesKey, "c1"])?.[0]?.deleted_at).toBeTruthy();
    expect(mockBack).toHaveBeenCalled();
  });

  test("Edit hands the message to the composer and dismisses without deleting", async () => {
    await renderSheet();

    await userEvent.setup().press(screen.getByRole("button", { name: "Edit" }));

    expect(useMessageEditStore.getState().editing).toEqual({ conversationId: "c1", messageId: "m2", body: "ship it frday" });
    expect(api.delete).not.toHaveBeenCalled();
    expect(mockBack).toHaveBeenCalled();
  });

  test("a message deleted from elsewhere while the sheet is open says it is gone and offers only Close", async () => {
    const client = await renderSheet();
    client.setQueryData([getChatMessagesKey, "c1"], [{ ...mine, deleted_at: "2026-09-28T10:03:00Z" }]);

    expect(await screen.findByText("This message is gone.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Edit" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Delete" })).toBeNull();
  });

  test("someone else's message offers Create ticket, and no Edit or Delete", async () => {
    mockParams.current = { conversationId: "c1", messageId: "m3" };
    await renderSheet();

    await userEvent.setup().press(await screen.findByRole("button", { name: "Create ticket" }));
    expect(screen.queryByRole("button", { name: "Edit" })).toBeNull();
    expect(mockReplace).toHaveBeenCalledWith({ pathname: "/chat/message-ticket", params: { conversationId: "c1", messageId: "m3" } });
  });

  test("a viewer who may file tickets nowhere gets no Create ticket", async () => {
    permissions = ["tickets:read"];
    mockParams.current = { conversationId: "c1", messageId: "m3" };
    await renderSheet();

    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/workspaces/ws-1/me"));
    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/projects?workspace_id=ws-1"));
    await act(async () => {});
    expect(screen.queryByRole("button", { name: "Create ticket" })).toBeNull();
    expect(screen.getByRole("button", { name: "Cancel" })).toBeTruthy();
  });

  test("a message that already has a ticket opens it instead of filing a second", async () => {
    mockParams.current = { conversationId: "c1", messageId: "m3" };
    const client = await renderSheet();
    client.setQueryData([getChatMessagesKey, "c1"], [mine, { ...theirs, ticket_id: "t-9", ticket_title: "Login loops" }]);

    await userEvent.setup().press(await screen.findByRole("button", { name: "Open ticket" }));

    expect(screen.queryByRole("button", { name: "Create ticket" })).toBeNull();
    expect(mockPush).toHaveBeenCalledWith("/board/ticket/t-9", { withAnchor: true });
  });

  test("a message whose ticket the viewer can't read offers no ticket at all", async () => {
    mockParams.current = { conversationId: "c1", messageId: "m3" };
    const client = await renderSheet();
    await screen.findByRole("button", { name: "Create ticket" });

    client.setQueryData([getChatMessagesKey, "c1"], [mine, { ...theirs, ticket_id: "t-9" }]);

    await waitFor(() => expect(screen.queryByRole("button", { name: /ticket/ })).toBeNull());
    expect(screen.getByRole("button", { name: "Cancel" })).toBeTruthy();
  });

  test("once its ticket is deleted, the message offers Create ticket again", async () => {
    mockParams.current = { conversationId: "c1", messageId: "m3" };
    const client = await renderSheet();
    client.setQueryData([getChatMessagesKey, "c1"], [mine, { ...theirs, ticket_id: "t-9", ticket_title: "Login loops" }]);
    await screen.findByRole("button", { name: "Open ticket" });

    await act(async () => dispatch(client)({ topic: "ticket.deleted", payload: { id: "t-9", project_id: "p-1" } } as never));

    expect(await screen.findByRole("button", { name: "Create ticket" })).toBeTruthy();
  });
});
