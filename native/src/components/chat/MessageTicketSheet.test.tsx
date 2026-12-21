import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, userEvent } from "@testing-library/react-native";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { MessageTicketSheet } from "@/components/chat/MessageTicketSheet";
import { getChatMessagesKey, markCachedMessageDeleted } from "@/hooks/ChatHooks";
import type { Message } from "@/models/Chat";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn() } }));

const mockBack = jest.fn();
const mockPush = jest.fn();
jest.mock("expo-router", () => ({
  useRouter: () => ({ back: mockBack, push: mockPush }),
  useLocalSearchParams: () => ({ conversationId: "c1", messageId: "m3" }),
}));

const report: Message = {
  id: "m3",
  conversation_id: "c1",
  author_id: "alice",
  author_kind: "user",
  body: "Login times out after a minute\n\nOn the staging build, every time.",
  mentions: null,
  created_at: "2026-12-21T10:00:00Z",
  updated_at: "2026-12-21T10:00:00Z",
};

const renderSheet = async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity } } });
  client.setQueryData([getChatMessagesKey, "c1"], [report]);
  await render(
    <QueryClientProvider client={client}>
      <MessageTicketSheet />
    </QueryClientProvider>,
  );
  return client;
};

const ticket = { id: "t-9", project_id: "p-2", number: 9, title: "Login times out after a minute" };

beforeEach(() => {
  mockBack.mockReset();
  mockPush.mockReset();
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  jest.mocked(api.post).mockReset();
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/me") {
      return { role_name: "Developer", permissions: [], projects: [{ project_id: "p-1", actions: ["tickets:read"] }, { project_id: "p-2", actions: ["tickets:write"] }], show_locked_actions: false };
    }
    if (url.startsWith("/api/projects?")) return [{ id: "p-1", name: "Docs", prefix: "DOC" }, { id: "p-2", name: "Acme App", prefix: "ACME" }];
    return [report];
  });
});

describe("MessageTicketSheet", () => {
  test("a refused filing shows the server's reason and keeps the sheet open", async () => {
    jest.mocked(api.post).mockRejectedValue(new ApiError(409, { message: "this message's ticket is in a project you cannot read" }, "POST failed: 409"));
    await renderSheet();

    await userEvent.setup().press(await screen.findByRole("button", { name: "Create ticket" }));

    expect(await screen.findByText(/project you cannot read/)).toBeTruthy();
    expect(mockBack).not.toHaveBeenCalled();
  });

  test("offers only the projects the viewer may file in, titles it from the first line, and links the message", async () => {
    jest.mocked(api.post).mockResolvedValue({ ticket, joined: false });
    const client = await renderSheet();

    expect(await screen.findByText(/everyone who can see Acme App's board/)).toBeTruthy();
    expect(screen.queryByText("Docs")).toBeNull();
    await userEvent.setup().press(screen.getByRole("button", { name: "Create ticket" }));

    expect(api.post).toHaveBeenCalledWith("/api/tickets/from-message", { message_id: "m3", project_id: "p-2", title: "Login times out after a minute" });
    expect(client.getQueryData<Message[]>([getChatMessagesKey, "c1"])?.[0]).toMatchObject({ ticket_id: "t-9", ticket_key: "ACME-9", ticket_title: "Login times out after a minute" });
    expect(mockBack).toHaveBeenCalled();
    expect(mockPush).not.toHaveBeenCalled();
  });

  test("a delete that lands while the filing is out stays deleted once it answers", async () => {
    let answer!: (value: unknown) => void;
    jest.mocked(api.post).mockImplementation(() => new Promise((resolve) => (answer = resolve)));
    const client = await renderSheet();

    await userEvent.setup().press(await screen.findByRole("button", { name: "Create ticket" }));
    await act(async () => markCachedMessageDeleted(client, "c1", "m3", "2026-12-21T10:00:05Z"));
    await act(async () => answer({ ticket, joined: false }));

    expect(client.getQueryData<Message[]>([getChatMessagesKey, "c1"])?.[0]).toMatchObject({ deleted_at: "2026-12-21T10:00:05Z", ticket_id: "t-9" });
  });

  test("a message someone already filed opens that ticket", async () => {
    jest.mocked(api.post).mockResolvedValue({ ticket, joined: true });
    await renderSheet();

    await userEvent.setup().press(await screen.findByRole("button", { name: "Create ticket" }));

    expect(mockPush).toHaveBeenCalledWith("/board/ticket/t-9", { withAnchor: true });
  });
});
