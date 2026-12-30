import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, userEvent, waitFor } from "@testing-library/react-native";

import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { DocScreen } from "@/components/docs/DocScreen";
import type { Message } from "@/models/Chat";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), put: jest.fn() } }));

const mockPush = jest.fn();
jest.mock("expo-router", () => ({ useRouter: () => ({ push: mockPush }), router: { push: jest.fn() } }));

const body = JSON.stringify({ type: "doc", content: [{ type: "paragraph", content: [{ type: "text", text: "Ship the new login flow on Monday." }] }] });
const doc = { id: "d-1", project_id: "p-1", folder_id: "f-1", title: "Launch plan", body, version: 1, archived: false, locked: false, created_at: "", updated_at: "" };
const note = (id: string, more: Partial<Message> = {}): Message => ({
  id, conversation_id: "c-1", author_id: "u-2", author_kind: "user", body: `${id} says`, mentions: null, created_at: new Date().toISOString(), updated_at: "", ...more,
});

let me: MyWorkspaceInfo;
let comments: Message[];

const renderComments = () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <DocScreen docId="d-1" openedOn="comments" />
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  me = { role_name: "Member", permissions: ["docs:read", "docs:thread"], show_locked_actions: false };
  comments = [
    note("open", { anchor: "new login flow" }),
    note("reply", { reply_to: "open" }),
    note("gone", { anchor: "on Tuesday" }),
    note("done", { anchor: "Ship the", resolved_at: "2026-12-18T00:00:00Z" }),
  ];
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  mockPush.mockReset();
  jest.mocked(api.put).mockReset();
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/me") return me;
    if (url === "/api/workspaces/ws-1/people") return { people: [{ user_id: "u-2", login: "alice", display_name: "Alice", avatar_url: "" }] };
    if (url === "/api/docs/d-1") return doc;
    if (url === "/api/chat/docs/d-1/comments") return { conversation_id: "c-1", comments };
    throw new Error(`unexpected GET ${url}`);
  });
});

describe("a doc's comments", () => {
  test("a refused resolve shows the server's reason and keeps the thread open", async () => {
    jest.mocked(api.put).mockRejectedValue(new ApiError(403, { message: "only its author resolves it here" }, "PUT failed: 403"));
    await renderComments();

    await userEvent.setup().press(await screen.findByRole("button", { name: "Resolve open says" }));

    expect(await screen.findByText(/only its author resolves it/)).toBeTruthy();
    expect(screen.getByRole("button", { name: "Resolve open says" })).toBeTruthy();
  });

  test("lists open threads with their quote and replies, flags a quote edited away, and keeps resolved ones behind a toggle", async () => {
    await renderComments();

    expect(await screen.findByText("new login flow")).toBeTruthy();
    expect(screen.getByText("reply says")).toBeTruthy();
    expect(screen.getAllByText("Text changed since this comment")).toHaveLength(1);
    expect(screen.queryByText("done says")).toBeNull();

    await userEvent.setup().press(screen.getByRole("button", { name: "Show resolved (1)" }));

    expect(screen.getByText("done says")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Reopen done says" })).toBeTruthy();
  });

  test("Resolve sends the resolve and the thread leaves the open list", async () => {
    jest.mocked(api.put).mockResolvedValue({ ...comments[0], resolved_at: "2026-12-19T00:00:00Z" });
    await renderComments();

    await userEvent.setup().press(await screen.findByRole("button", { name: "Resolve open says" }));

    expect(api.put).toHaveBeenCalledWith("/api/chat/messages/open/resolved", { resolved: true });
    expect(await screen.findByRole("button", { name: "Show resolved (2)" })).toBeTruthy();
    expect(screen.queryByText("new login flow")).toBeNull();
  });

  test("a role without the doc thread reads the comments but gets no Comment, Reply or Resolve", async () => {
    me = { role_name: "Client", permissions: ["docs:read"], show_locked_actions: false };
    await renderComments();

    expect(await screen.findByText("new login flow")).toBeTruthy();
    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/workspaces/ws-1/me"));
    await act(async () => {});
    expect(screen.queryByRole("button", { name: "Comment" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Reply to open says" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Resolve open says" })).toBeNull();
  });
});
