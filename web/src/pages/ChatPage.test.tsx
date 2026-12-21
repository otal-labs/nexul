import { notifyManager, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { Link, MemoryRouter, Route, Routes } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { getChatConversationsKey, upsertCachedMessage } from "@/hooks/ChatHooks";
import type { Message } from "@/models/Chat";
import { ChatPage } from "@/pages/ChatPage";
import { useWorkspaceStore } from "@/stores/workspaceStore";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn() },
}));

// Every message row asks for the delete confirmation hook once per render, so counting its calls counts row renders.
const rows = vi.hoisted(() => ({ renders: 0 }));
vi.mock("@/hooks/useConfirmationDialog", async () => {
  const actual = await vi.importActual<typeof import("@/hooks/useConfirmationDialog")>("@/hooks/useConfirmationDialog");
  return {
    ...actual,
    useConfirmationDialog: () => {
      rows.renders += 1;
      return actual.useConfirmationDialog();
    },
  };
});

const meResponse = {
  user: { id: "u1", provider: "github", provider_user_id: "1", login: "onik97", name: "Onik", avatar_url: "", first_login_done: true, created_at: "" },
  needs_owner_wizard: false,
  needs_first_login_wizard: false,
};

const conversations = [
  { id: "c1", workspace_id: "ws-1", kind: "channel", name: "general", created_by: "u1", created_at: "", updated_at: "" },
  { id: "c2", workspace_id: "ws-1", kind: "doc_thread", doc_id: "doc-1", created_by: "u1", created_at: "", updated_at: "" },
];

// The viewer's answers on a channel: they read it and post in it unless a test says otherwise.
let explanation: { effective: { action: string; allowed: boolean; source: { kind: string; sentence: string } }[] };

const renderPage = (path = "/acme/chat", staleTime = 0) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime } } });
  const view = render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>
        <Link to="/acme/chat/tt-2">Next thread</Link>
        <Routes>
          <Route path="/acme/chat" element={<ChatPage />} />
          <Route path="/acme/chat/:conversationId" element={<ChatPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return { ...view, client };
};

beforeEach(() => {
  explanation = { effective: [{ action: "channels:post", allowed: true, source: { kind: "role", sentence: "Allowed by role Member" } }] };
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  vi.mocked(api.get).mockReset();
  vi.mocked(api.post).mockReset();
  vi.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/chat/conversations") return { data: conversations };
    if (url === "/api/chat/unread") return { data: {} };
    if (url === "/api/auth/me") return { data: meResponse };
    if (url.startsWith("/api/chat/conversations/")) return { data: [] };
    if (url === "/api/workspaces/ws-1/people") return { data: { people: [] } };
    if (url === "/api/permissions/explain") return { data: explanation };
    if (url === "/api/projects") return { data: [] };
    return { data: {} };
  });
});

describe("ChatPage", () => {
  it("a bare /chat opens the first channel", async () => {
    renderPage();
    expect(await screen.findByLabelText("Message")).toBeInTheDocument();
    expect(screen.getByPlaceholderText("Message general…")).toBeInTheDocument();
  });

  it("a channel the viewer may not post in shows why instead of the composer", async () => {
    explanation = { effective: [{ action: "channels:post", allowed: false, source: { kind: "rule", sentence: "Denied on channel #general for role Client" } }] };
    renderPage();
    expect(await screen.findByText("You can read #general but not post in it.")).toBeInTheDocument();
    expect(screen.getByText("Denied on channel #general for role Client")).toBeInTheDocument();
    expect(screen.queryByLabelText("Message")).not.toBeInTheDocument();
  });

  it("says so when the URL names a conversation that is not in the workspace", async () => {
    renderPage("/acme/chat/gone");
    expect(await screen.findByText("Conversation not found")).toBeInTheDocument();
  });

  describe("on ticket threads, which the list leaves out", () => {
    const thread = (id: string) => ({ id, workspace_id: "ws-1", kind: "ticket_thread", ticket_id: `t-${id}`, created_by: "u1", created_at: "", updated_at: "" });
    let whole: () => Promise<{ data: unknown }>;

    beforeEach(() => {
      const answer = vi.mocked(api.get).getMockImplementation()!;
      vi.mocked(api.get).mockImplementation(async (url, config) => {
        if (url === "/api/plays/runs") return { data: [] };
        if (url === "/api/tickets/t-tt-1") return { data: { id: "t-tt-1", title: "Login loops" } };
        if (url === "/api/tickets/t-tt-2") return { data: { id: "t-tt-2", title: "Checkout" } };
        if (url !== "/api/chat/conversations") return answer(url, config);
        return (config?.params as { kind?: string }).kind ? { data: conversations } : whole();
      });
    });

    it("opens one started after the last one was opened, inside the app's stale time", async () => {
      whole = async () => ({ data: [...conversations, thread("tt-1")] });
      renderPage("/acme/chat/tt-1", 30_000);
      expect(await screen.findAllByText("Login loops")).not.toHaveLength(0);

      whole = async () => ({ data: [...conversations, thread("tt-1"), thread("tt-2")] });
      fireEvent.click(screen.getByText("Next thread"));
      expect(await screen.findAllByText("Checkout")).not.toHaveLength(0);
      expect(screen.queryByText("Conversation not found")).not.toBeInTheDocument();
    });

    it("keeps the open thread on screen while its list is read again", async () => {
      whole = async () => ({ data: [...conversations, thread("tt-1")] });
      const { client } = renderPage("/acme/chat/tt-1");
      const composer = await screen.findByLabelText("Message");

      whole = () => new Promise(() => {});
      await act(async () => {
        void client.invalidateQueries({ queryKey: [getChatConversationsKey] });
        await new Promise<void>((rendered) => notifyManager.schedule(rendered));
      });
      expect(client.isFetching()).toBeGreaterThan(0);
      expect(screen.getByLabelText("Message")).toBe(composer);
    });
  });

  it("a workspace with no conversations shows the empty state instead of redirecting", async () => {
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url === "/api/chat/conversations") return { data: [] };
      return { data: {} };
    });
    renderPage();
    expect(await screen.findByText("No conversations yet")).toBeInTheDocument();
  });
});

// The reported bug: a member without members:write saw the Owner's raw user id as the DM's name and the message author.
describe("ChatPage for a member without members:write", () => {
  const dm = { id: "c3", workspace_id: "ws-1", kind: "dm", participant_ids: ["u1", "u-lewis"], created_by: "u-lewis", created_at: "", updated_at: "" };
  const sup = { id: "m1", conversation_id: "c3", author_id: "u-lewis", author_kind: "user", body: "Sup man", mentions: null, created_at: "2026-09-29T00:00:00Z", updated_at: "2026-09-29T00:00:00Z" };

  const stagePeople = (displayName: string) => {
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url === "/api/chat/conversations") return { data: [dm] };
      if (url === "/api/chat/unread") return { data: {} };
      if (url === "/api/auth/me") return { data: meResponse };
      if (url.startsWith("/api/chat/conversations/c3/messages")) return { data: [sup] };
      if (url === "/api/workspaces/ws-1/members") throw Object.assign(new Error("forbidden"), { response: { status: 403 } });
      if (url === "/api/workspaces/ws-1/people") {
        return {
          data: {
            people: [
              { user_id: "u1", login: "onik97", display_name: "Onik", avatar_url: "" },
              { user_id: "u-lewis", login: "LewisWelch94", display_name: displayName, avatar_url: "" },
            ],
          },
        };
      }
      if (url === "/api/projects") return { data: [] };
      return { data: {} };
    });
  };

  it("names the DM and its author by their display name", async () => {
    stagePeople("Lewis");
    renderPage("/acme/chat/c3");
    expect(await screen.findByText("Sup man")).toBeInTheDocument();
    // The thread header, the conversation's start and the message author.
    expect(await screen.findAllByText("Lewis")).toHaveLength(3);
    expect(screen.queryByText("u-lewis")).not.toBeInTheDocument();
  });

  it("falls back to the login when they have no display name", async () => {
    stagePeople("");
    renderPage("/acme/chat/c3");
    expect(await screen.findByText("Sup man")).toBeInTheDocument();
    // The thread header, the conversation's start and the message author.
    expect(await screen.findAllByText("LewisWelch94")).toHaveLength(3);
    expect(screen.queryByText("u-lewis")).not.toBeInTheDocument();
  });
});

describe("ChatPage live messages", () => {
  const history: Message[] = Array.from({ length: 6 }, (_, i) => ({
    id: `m${i}`,
    conversation_id: "c1",
    author_id: i % 2 === 0 ? "u1" : "u2",
    author_kind: "user",
    body: `Message ${i}`,
    mentions: null,
    created_at: `2026-09-29T00:0${i}:00Z`,
    updated_at: `2026-09-29T00:0${i}:00Z`,
  }));
  // A bot is no one the people directory knows, so its author is looked up as an unknown person on every render.
  history.push({ ...history[0]!, id: "m-bot", author_id: "bot-1", author_kind: "bot", author_name: "Deploys", body: "Deployed api 1.4.0" });

  it("renders only the arriving message's row when a message lands in an open conversation", async () => {
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url === "/api/chat/conversations") return { data: conversations };
      if (url === "/api/chat/unread") return { data: {} };
      if (url === "/api/auth/me") return { data: meResponse };
      if (url.startsWith("/api/chat/conversations/c1/messages")) return { data: history };
      if (url === "/api/permissions/explain") return { data: explanation };
      if (url === "/api/workspaces/ws-1/people") {
        return { data: { people: [{ user_id: "u1", login: "onik97", display_name: "Onik", avatar_url: "" }, { user_id: "u2", login: "lena", display_name: "Lena", avatar_url: "" }] } };
      }
      if (url === "/api/projects") return { data: [] };
      return { data: {} };
    });
    vi.mocked(api.post).mockResolvedValue({ data: {} });
    const { client } = renderPage("/acme/chat/c1");
    expect(await screen.findByText("Message 5")).toBeInTheDocument();
    expect(await screen.findAllByText("Lena")).not.toHaveLength(0);

    rows.renders = 0;
    await act(async () => {
      upsertCachedMessage(client, { ...history[1]!, id: "m6", body: "Message 6", created_at: "2026-09-29T00:06:00Z", updated_at: "2026-09-29T00:06:00Z" });
    });

    expect(await screen.findByText("Message 6")).toBeInTheDocument();
    expect(rows.renders).toBe(1);
  });
});
