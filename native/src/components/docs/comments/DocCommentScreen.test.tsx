import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, userEvent } from "@testing-library/react-native";

import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { DocCommentScreen } from "@/components/docs/comments/DocCommentScreen";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn() } }));

const mockBack = jest.fn();
jest.mock("expo-router", () => ({ useRouter: () => ({ back: mockBack }) }));
jest.mock("expo-router/react-navigation", () => ({ useHeaderHeight: () => 0 }));

const text = "Ship the new login flow on Monday.";
const body = JSON.stringify({ type: "doc", content: [{ type: "paragraph", content: [{ type: "text", text }] }] });
const doc = { id: "d-1", project_id: "p-1", title: "Launch plan", body, version: 1, archived: false, locked: false, created_at: "", updated_at: "" };
const me: MyWorkspaceInfo = { role_name: "Member", permissions: ["docs:read", "docs:thread"], show_locked_actions: false };
const root = { id: "m-1", conversation_id: "c-1", author_id: "u-2", author_kind: "user", body: "Which Monday?", mentions: null, created_at: "", updated_at: "", anchor: "on Monday" };

const renderScreen = (replyTo?: string) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <DocCommentScreen docId="d-1" replyTo={replyTo} />
    </QueryClientProvider>,
  );
};

const select = (start: number, end: number) =>
  fireEvent(screen.getByLabelText("Doc text"), "selectionChange", { nativeEvent: { selection: { start, end } } });

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  mockBack.mockReset();
  jest.mocked(api.post).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/chat/docs/d-1/thread") return { id: "c-1" };
    return { ...root, id: "m-2", body: "posted" };
  });
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/me") return me;
    if (url === "/api/workspaces/ws-1/people") return { people: [] };
    if (url === "/api/docs/d-1") return doc;
    if (url === "/api/chat/docs/d-1/comments") return { conversation_id: "c-1", comments: [root] };
    throw new Error(`unexpected GET ${url}`);
  });
});

describe("DocCommentScreen", () => {
  test("posts nothing until some text is selected", async () => {
    await renderScreen();
    await userEvent.setup().type(await screen.findByLabelText("Comment"), "Say which Monday");

    await userEvent.setup().press(await screen.findByRole("button", { name: "Post comment" }));

    expect(api.post).not.toHaveBeenCalled();
  });

  test("a refused post shows the server's reason and stays open", async () => {
    jest.mocked(api.post).mockRejectedValue(new ApiError(403, { message: "you can't comment on this doc" }, "POST failed: 403"));
    await renderScreen();
    await screen.findByLabelText("Doc text");
    await select(9, 23);
    await userEvent.setup().type(screen.getByLabelText("Comment"), "Is this the passkey flow?");

    await userEvent.setup().press(screen.getByRole("button", { name: "Post comment" }));

    expect(await screen.findByText(/can't comment on this doc/)).toBeTruthy();
    expect(mockBack).not.toHaveBeenCalled();
  });

  test("selecting text and writing posts a comment anchored to the selection, starting the doc's thread first", async () => {
    await renderScreen();
    await screen.findByLabelText("Doc text");
    await select(9, 23);
    expect(screen.getByText("new login flow")).toBeTruthy();
    await userEvent.setup().type(screen.getByLabelText("Comment"), "Is this the passkey flow?");

    await userEvent.setup().press(screen.getByRole("button", { name: "Post comment" }));

    expect(jest.mocked(api.post).mock.calls).toEqual([
      ["/api/chat/docs/d-1/thread", { workspace_id: "ws-1" }],
      ["/api/chat/conversations/c-1/messages", { body: "Is this the passkey flow?", anchor: "new login flow" }],
    ]);
    expect(mockBack).toHaveBeenCalled();
  });

  test("a reply shows the thread it answers and posts under it", async () => {
    await renderScreen("m-1");
    expect(await screen.findByText("Which Monday?")).toBeTruthy();
    await userEvent.setup().type(screen.getByLabelText("Reply"), "The 22nd");

    await userEvent.setup().press(screen.getByRole("button", { name: "Send reply" }));

    expect(api.post).toHaveBeenLastCalledWith("/api/chat/conversations/c-1/messages", { body: "The 22nd", reply_to: "m-1" });
  });
});
