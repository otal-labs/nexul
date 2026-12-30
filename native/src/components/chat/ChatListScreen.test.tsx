import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, userEvent } from "@testing-library/react-native";

import { api } from "@/api/client";
import { ChatListScreen } from "@/components/chat/ChatListScreen";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("expo-secure-store", () => ({ getItem: () => null, setItem: jest.fn(), deleteItemAsync: jest.fn() }));

const mockPush = jest.fn();
jest.mock("expo-router", () => ({ useRouter: () => ({ push: mockPush }) }));

jest.mock("@/api/client", () => ({
  api: { get: jest.fn(), post: jest.fn() },
}));

const get = jest.mocked(api.get);

const responses: Record<string, unknown> = {
  "/api/auth/me": { user: { id: "me", login: "oscar", name: "Oscar" } },
  "/api/workspaces": [{ id: "w1", name: "Main" }],
  "/api/workspaces/w1/people": {
    people: [
      { user_id: "me", login: "oscar", display_name: "Oscar", avatar_url: "" },
      { user_id: "ana", login: "ana", display_name: "", avatar_url: "" },
    ],
  },
  "/api/chat/conversations?workspace_id=w1": [
    { id: "c1", workspace_id: "w1", kind: "channel", name: "general", created_by: "me", created_at: "", updated_at: "" },
    { id: "c2", workspace_id: "w1", kind: "dm", participant_ids: ["me", "ana"], created_by: "me", created_at: "", updated_at: "" },
    { id: "c3", workspace_id: "w1", kind: "voice_channel", name: "standup", created_by: "me", created_at: "", updated_at: "" },
    { id: "c4", workspace_id: "w1", kind: "interview_thread", name: "Release interview", created_by: "me", created_at: "", updated_at: "" },
  ],
  "/api/chat/unread?workspace_id=w1": { c1: 3 },
};

const renderScreen = () =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity } } })}>
      <ChatListScreen />
    </QueryClientProvider>,
  );

// react-native loads ScrollView on first use and a cold transform cache takes seconds, which would land inside the first findBy instead of render.
beforeAll(() => {
  void jest.requireActual("react-native").ScrollView;
});

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "w1" });
});

describe("ChatListScreen", () => {
  beforeEach(() => {
    get.mockReset();
    mockPush.mockReset();
    get.mockImplementation(async (path: string) => {
      if (path in responses) return responses[path];
      throw new Error(`unexpected GET ${path}`);
    });
  });

  test("a failed load shows the error, not an empty list", async () => {
    get.mockImplementation(async (path: string) => {
      if (path === "/api/workspaces") return [{ id: "w1", name: "Main" }];
      throw new Error("conversations failed");
    });
    await renderScreen();

    expect(await screen.findByText("conversations failed")).toBeTruthy();
    expect(screen.queryByText("No conversations yet")).toBeNull();
  });

  test("thread rows are named after their ticket and doc, not the generic kind", async () => {
    const threads = [
      { id: "t1", workspace_id: "w1", kind: "ticket_thread", ticket_id: "tk1", created_by: "me", created_at: "", updated_at: "" },
      { id: "t2", workspace_id: "w1", kind: "doc_thread", doc_id: "d1", doc_title: "Incident review", created_by: "me", created_at: "", updated_at: "" },
    ];
    get.mockImplementation(async (path: string) => {
      if (path === "/api/chat/conversations?workspace_id=w1") return threads;
      if (path === "/api/tickets/tk1") return { id: "tk1", project_id: "p1", number: 7, title: "Fix login redirect" };
      if (path === "/api/projects/p1") return { id: "p1", name: "Checkout", prefix: "CHK" };
      if (path in responses) return responses[path];
      throw new Error(`unexpected GET ${path}`);
    });
    await renderScreen();

    expect(await screen.findByText("CHK-7 Fix login redirect")).toBeTruthy();
    expect(await screen.findByText("Incident review")).toBeTruthy();
  });

  test("rows show channels and DMs by name with the unread count, and voice channels and interviews are left out", async () => {
    await renderScreen();

    expect(await screen.findByRole("button", { name: "general" })).toBeTruthy();
    expect(await screen.findByRole("button", { name: "ana" })).toBeTruthy();
    expect(screen.getByLabelText("3 unread")).toBeTruthy();
    expect(screen.queryByText("standup")).toBeNull();
    expect(screen.queryByText("Threads")).toBeNull();
  });

  test("a private channel is named private, a public one is not", async () => {
    get.mockImplementation(async (path: string) => {
      if (path === "/api/chat/conversations?workspace_id=w1")
        return [
          { id: "c1", workspace_id: "w1", kind: "channel", name: "general", private: false, created_by: "me", created_at: "", updated_at: "" },
          { id: "c4", workspace_id: "w1", kind: "channel", name: "clients", private: true, created_by: "me", created_at: "", updated_at: "" },
        ];
      if (path in responses) return responses[path];
      throw new Error(`unexpected GET ${path}`);
    });
    await renderScreen();

    expect(await screen.findByRole("button", { name: "clients, private" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "general" })).toBeTruthy();
  });

  // Naming a ticket thread fetches its ticket, so a workspace with hundreds would send as many requests on open.
  test("a long kind mounts its first eight rows, and the rest only when asked", async () => {
    const threads = Array.from({ length: 11 }, (_, i) => ({ id: `t${i}`, workspace_id: "w1", kind: "ticket_thread", ticket_id: `tk${i}`, created_by: "me", created_at: "", updated_at: "" }));
    get.mockImplementation(async (path: string) => {
      if (path === "/api/chat/conversations?workspace_id=w1") return threads;
      if (path === "/api/chat/unread?workspace_id=w1") return { t10: 2 };
      const ticket = /^\/api\/tickets\/tk(\d+)$/.exec(path)?.[1];
      if (ticket) return { id: `tk${ticket}`, project_id: "p1", number: Number(ticket), title: `Ticket ${ticket}` };
      if (path === "/api/projects/p1") return { id: "p1", name: "Checkout", prefix: "CHK" };
      if (path in responses) return responses[path];
      throw new Error(`unexpected GET ${path}`);
    });
    await renderScreen();
    const named = () => new Set(get.mock.calls.map(([path]) => path).filter((path) => path.startsWith("/api/tickets/"))).size;

    // The unread one stands above the fold with the first eight.
    expect(await screen.findByLabelText("2 unread")).toBeTruthy();
    expect(await screen.findByText("CHK-7 Ticket 7")).toBeTruthy();
    expect(named()).toBe(9);
    await userEvent.press(screen.getByRole("button", { name: "2 more in Threads" }));

    expect(await screen.findByText("CHK-9 Ticket 9")).toBeTruthy();
    expect(named()).toBe(11);
  });

  test("what is unread leads the list, and leaves its own section", async () => {
    get.mockImplementation(async (path: string) => {
      if (path === "/api/chat/unread?workspace_id=w1") return { c2: 1 };
      if (path in responses) return responses[path];
      throw new Error(`unexpected GET ${path}`);
    });
    await renderScreen();

    await screen.findByLabelText("1 unread");
    expect(screen.getAllByRole("heading", { name: /^(Unread|Channels|Direct messages)$/ }).map((head) => head.props.children)).toEqual(["Unread", "Channels"]);
    expect(screen.getAllByRole("button", { name: "ana" })).toHaveLength(1);
  });

  test("tapping a row opens its thread", async () => {
    await renderScreen();

    await userEvent.press(await screen.findByRole("button", { name: "general" }));

    expect(mockPush).toHaveBeenCalledWith({ pathname: "/chat/[id]", params: { id: "c1" } });
  });
});
