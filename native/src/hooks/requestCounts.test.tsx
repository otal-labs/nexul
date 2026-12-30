import { QueryClient, QueryClientProvider, focusManager, notifyManager } from "@tanstack/react-query";
import { act, render, screen, waitFor } from "@testing-library/react-native";
import { createContext, type ReactNode } from "react";
import { AppState } from "react-native";

import { api } from "@/api/client";
import { fetchAbout } from "@/api/connect";
import { ApiError } from "@/api/errors";
import { BoardScreen } from "@/components/board/BoardScreen";
import { TicketScreen } from "@/components/board/TicketScreen";
import { ChatListScreen } from "@/components/chat/ChatListScreen";
import { ChatThreadScreen } from "@/components/chat/ChatThreadScreen";
import { VersionGate } from "@/components/connect/VersionGate";
import { DeploysScreen } from "@/components/deploys/DeploysScreen";
import { InboxScreen } from "@/components/inbox/InboxScreen";
import { ScreenReads } from "@/components/screen/ScreenReads";
import { useFetchMe } from "@/hooks/AuthHooks";
import { upsertCachedMessage } from "@/hooks/ChatHooks";
import { useFetchUnreadCount } from "@/hooks/NotificationHooks";
import { dispatch } from "@/hooks/useLiveEvents";
import { useAreaAccess, useEnsureWorkspaceSelected } from "@/hooks/WorkspaceHooks";
import { keepAnswers } from "@/lib/keptAnswers";
import { followReturns } from "@/lib/returnReads";
import { emptyPhone } from "@/lib/sqliteFake";
import type { Message } from "@/models/Chat";
import { useBoardStore } from "@/stores/boardStore";
import { useSessionStore } from "@/stores/sessionStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("expo-sqlite", () => jest.requireActual<typeof import("@/lib/sqliteFake")>("@/lib/sqliteFake").sqliteFake);
jest.mock("expo-secure-store", () => ({ getItem: () => null, setItem: jest.fn(), deleteItemAsync: jest.fn() }));
jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn() } }));
jest.mock("@/api/connect", () => ({ fetchAbout: jest.fn() }));

// Each pushed screen reads its own route params, as it does on its own stack.
const mockParams = createContext<Record<string, string>>({});
jest.mock("expo-router", () => ({
  useRouter: () => ({ push: jest.fn() }),
  useNavigation: () => ({ isFocused: () => true }),
  useIsFocused: () => true,
  useLocalSearchParams: () => jest.requireActual<typeof import("react")>("react").useContext(mockParams),
  Stack: { Screen: () => null },
}));
jest.mock("react-native-enriched-markdown", () => jest.requireActual("react-native-enriched-markdown/jest"));

// Jest has no layout pass, so the list renders the slice of rows a scroll position would mount, and scrollTo moves it.
const mockScroll = {
  start: 0,
  size: Infinity,
  listeners: new Set<() => void>(),
  to(start: number) {
    this.start = start;
    this.listeners.forEach((listener) => listener());
  },
};
jest.mock("@legendapp/list/react-native", () => ({
  LegendList: (props: { data: unknown[]; keyExtractor: (item: unknown) => string; renderItem: (info: { item: unknown }) => unknown; ListHeaderComponent?: unknown }) => {
    const { Fragment, createElement, useSyncExternalStore } = jest.requireActual<typeof import("react")>("react");
    const subscribe = (listener: () => void) => {
      mockScroll.listeners.add(listener);
      return () => void mockScroll.listeners.delete(listener);
    };
    const start = useSyncExternalStore(subscribe, () => mockScroll.start);
    return [
      createElement(Fragment, { key: "header" }, props.ListHeaderComponent as never),
      ...props.data.slice(start, start + mockScroll.size).map((item) => createElement(Fragment, { key: props.keyExtractor(item) }, props.renderItem({ item }) as never)),
    ];
  },
}));

// Counts how many times a message row's body renders: every render of a row reaches it once.
const mockRenders = { messageBody: 0 };
jest.mock("@/components/chat/MessageBody", () => {
  const actual = jest.requireActual<typeof import("@/components/chat/MessageBody")>("@/components/chat/MessageBody");
  const { createElement } = jest.requireActual<typeof import("react")>("react");
  return {
    MessageBody: (props: React.ComponentProps<typeof actual.MessageBody>) => {
      mockRenders.messageBody += 1;
      return createElement(actual.MessageBody, props);
    },
  };
});

// Query notifications otherwise land on a zero timeout after act has returned.
notifyManager.setScheduler((callback) => callback());

const get = jest.mocked(api.get);

const message = (n: number): Message => ({
  id: `m${n}`,
  conversation_id: "c1",
  author_id: ["ana", "bo", "me"][n % 3] ?? "ana",
  author_kind: "user",
  body: n % 4 === 0 ? `see [the spec](https://nexul.example.com/docs/d1) and **this** ${n}` : `message ${n}`,
  mentions: null,
  created_at: `2026-09-28T10:${String(n).padStart(2, "0")}:00Z`,
  updated_at: `2026-09-28T10:${String(n).padStart(2, "0")}:00Z`,
});

const ticket = (id: string, number: number) => ({
  id, project_id: "p-1", type_id: "", title: `Ticket ${number}`, body: "", status: "st-todo", position: 0, number, developer: "", tester: "", labels: null,
  created_at: "2026-11-25T10:00:00Z", updated_at: "2026-11-25T10:00:00Z",
});

const run = (id: string) => ({
  id, workspace_id: "ws-1", play_id: "pl-1", play_label: "Fix with AI", target_type: "ticket", target_id: "t-1", project_id: "p-1", starter_id: "me",
  custom_instructions: "", state: "running", started_at: "2026-09-28T10:00:00Z", ended_at: null, last_error: "", activity: [],
});

const LANE = "/api/tickets/lanes?workspace_id=ws-1&lane=needs_you&limit=5";

const responses: Record<string, unknown> = {
  "/api/auth/me": { user: { id: "me", login: "oscar", name: "Oscar" } },
  "/api/workspaces": [{ id: "ws-1", name: "Acme", slug: "acme" }],
  "/api/workspaces/ws-1/me": {
    role_name: "Member",
    roles: [{ id: "r-member", name: "Member", is_owner: false }],
    permissions: [],
    projects: [{ project_id: "p-1", actions: ["tickets:read", "docs:read", "stacks:read", "deploys:read"] }],
  },
  "/api/workspaces/ws-1/people": {
    people: [
      { user_id: "ana", login: "ana", display_name: "Ana", avatar_url: "" },
      { user_id: "bo", login: "bo", display_name: "Bo", avatar_url: "" },
      { user_id: "me", login: "oscar", display_name: "Oscar", avatar_url: "" },
    ],
  },
  "/api/notifications?workspace_id=ws-1": [
    { id: "n1", user_id: "me", workspace_id: "ws-1", kind: "ticket.assigned", subject_type: "ticket", subject_id: "t-1", subject_title: "Ticket 1", read: false, created_at: "2026-09-28T10:00:00Z" },
  ],
  "/api/notifications/unread-count?workspace_id=ws-1": { count: 1 },
  "/api/chat/conversations?workspace_id=ws-1": [
    { id: "c1", workspace_id: "ws-1", kind: "channel", name: "general", created_by: "me", created_at: "", updated_at: "" },
    { id: "c2", workspace_id: "ws-1", kind: "ticket_thread", ticket_id: "t-2", created_by: "me", created_at: "", updated_at: "" },
    { id: "c3", workspace_id: "ws-1", kind: "ticket_thread", ticket_id: "t-3", created_by: "me", created_at: "", updated_at: "" },
    { id: "c4", workspace_id: "ws-1", kind: "doc_thread", doc_id: "d1", doc_title: "Spec", created_by: "me", created_at: "", updated_at: "" },
  ],
  "/api/chat/unread?workspace_id=ws-1": { c1: 0 },
  "/api/chat/conversations/c1/messages?limit=100": Array.from({ length: 40 }, (_, i) => message(i + 1)),
  "/api/attachments?conversation_id=c1": [],
  "/api/chat/conversations/c1/scheduled-messages": [],
  "/api/voice/occupancy": {},
  "/api/permissions/explain?resource_type=channel&resource_id=c1": { effective: [] },
  "/api/pairing/computers": { computers: [] },
  "/api/projects?workspace_id=ws-1": [{ id: "p-1", name: "Nexul", prefix: "NEX" }],
  "/api/projects/p-1/ticket-counts": { tickets_by_status: { "st-todo": 3 } },
  "/api/projects/p-1": { id: "p-1", name: "Nexul", prefix: "NEX" },
  "/api/statuses?project_id=p-1": [{ id: "st-todo", name: "Todo", position: 0, kind: "backlog" }],
  "/api/ticket-types?project_id=p-1": [],
  "/api/categories?project_id=p-1": [],
  "/api/tickets?project_id=p-1&without=body": [ticket("t-1", 1), ticket("t-2", 2), ticket("t-3", 3)],
  "/api/tickets?project_id=p-1&without=body&open=true": [ticket("t-1", 1), ticket("t-2", 2), ticket("t-3", 3)],
  "/api/tickets/t-1": ticket("t-1", 1),
  "/api/tickets/t-1/ticket-links": { parent: null, children: [] },
  "/api/tickets/t-1/release": null,
  "/api/tickets/sub-progress": {},
  "/api/tickets/t-1/evidence": { heads: [], checks: [], tests: [], reports: [], proven: false },
  "/api/tickets/evidence?project_id=p-1": {},
  [LANE]: { items: [], total: 0, counts: { needs_you: 0, working: 0, in_review: 0, ready_to_merge: 0 } },
  "/api/ticket-views?project_id=p-1": [
    {
      id: "v-1", project_id: "p-1", name: "Todo", shared: false, mine: true,
      filter: { category_id: null, status_ids: ["st-todo"], labels: [], type_id: "", developers: [], unblocked: false, search: "", priorities: [] },
    },
  ],
  "/api/tickets/t-2": ticket("t-2", 2),
  "/api/tickets/t-3": ticket("t-3", 3),
  "/api/stacks?workspace_id=ws-1": [
    { id: "s-1", project_id: "p-1", name: "api", machine: "box-1", strategy: "run", managed: true },
    { id: "s-2", project_id: "p-1", name: "worker", machine: "box-1", strategy: "run", managed: true },
  ],
  "/api/stacks/catalog?workspace_id=ws-1": [],
  "/api/plays/queue?target_type=ticket&target_id=t-1": { items: [] },
  "/api/plays/runs/active?target_type=ticket&project_id=p-1": { play_labels: { "t-1": "Implement" } },
  "/api/plays/runs?target_type=ticket&target_id=t-1&steps=last": [run("r-1")],
  "/api/stacks/s-1/deploys?limit=1": { items: [], total: 0, last_healthy: null },
  "/api/stacks/s-2/deploys?limit=1": { items: [], total: 0, last_healthy: null },
};

const unexpected: string[] = [];

// What the root and tab layouts read around the screens: the viewer, the workspace, the Inbox badge, the tab gates.
const Shell = () => {
  useFetchMe(true);
  useEnsureWorkspaceSelected();
  useFetchUnreadCount();
  useAreaAccess();
  return null;
};

// Which screen is in front, and the way to bring another one there, as a tab press does.
const front = { name: "inbox", listeners: new Map<string, () => void>() };
const show = (name: string) => {
  front.name = name;
  front.listeners.get(name)?.();
};
const navigationOf = (name: string) => ({
  isFocused: () => front.name === name,
  addListener: (_event: "focus", listener: () => void) => {
    front.listeners.set(name, listener);
    return () => void front.listeners.delete(name);
  },
});
const navigations = Object.fromEntries(["inbox", "chats", "chat", "board", "ticket", "deploys"].map((name) => [name, navigationOf(name)]));
const At = ({ name, children }: { name: string; children: ReactNode }) => <ScreenReads navigation={navigations[name] ?? navigationOf(name)}>{children}</ScreenReads>;

const Pushed = ({ id, children }: { id: string; children: ReactNode }) => <mockParams.Provider value={{ id }}>{children}</mockParams.Provider>;

// A session that has visited every tab: each tab's root stays mounted, Chat has a channel open and Board a ticket.
const Session = () => (
  <VersionGate>
    <Shell />
    <At name="inbox">
      <InboxScreen />
    </At>
    <At name="chats">
      <ChatListScreen />
    </At>
    <At name="chat">
      <Pushed id="c1">
        <ChatThreadScreen />
      </Pushed>
    </At>
    <At name="board">
      <BoardScreen />
    </At>
    <At name="ticket">
      <Pushed id="t-1">
        <TicketScreen />
      </Pushed>
    </At>
    <At name="deploys">
      <DeploysScreen />
    </At>
  </VersionGate>
);

// The GET paths sent while run happens, once every refetch it started has settled.
const requestsDuring = async (client: QueryClient, run: () => Promise<void> | void): Promise<string[]> => {
  const before = get.mock.calls.length;
  await act(async () => {
    await run();
  });
  await waitFor(() => expect(client.isFetching()).toBe(0));
  return get.mock.calls.slice(before).map(([path]) => path);
};

// The app's own client reads everything again on a return; each screen narrows that to its turn in front.
const newClient = () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, refetchOnWindowFocus: "always", refetchOnReconnect: "always" } } });
  followReturns(client);
  return client;
};

const comeBack = () => {
  focusManager.setFocused(false);
  focusManager.setFocused(true);
};

const renderSession = async () => {
  const client = newClient();
  await render(
    <QueryClientProvider client={client}>
      <Session />
    </QueryClientProvider>,
  );
  await waitFor(() => expect(client.isFetching()).toBe(0));
  return client;
};

beforeEach(() => {
  unexpected.length = 0;
  front.name = "inbox";
  mockScroll.start = 0;
  mockScroll.size = Infinity;
  get.mockReset().mockImplementation(async (path: string) => {
    if (path in responses) return responses[path];
    unexpected.push(path);
    throw new Error(`unexpected GET ${path}`);
  });
  jest.mocked(api.post).mockReset().mockResolvedValue(null);
  jest.mocked(fetchAbout).mockReset().mockResolvedValue({ product: "nexul", version: "v9.0.0" });
  useSessionStore.getState().signIn("https://nexul.example.com", "ses_abc");
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  useBoardStore.setState({ selectedProjectId: "p-1", views: {}, looks: {} });
});

afterEach(() => {
  expect(unexpected).toEqual([]);
  focusManager.setFocused(undefined);
});

// Ticket frames carry the whole ticket, as the server publishes them.
const ticketFrame = (topic: string, id: string) => ({
  topic,
  type: "event",
  payload: { ticket: { ...ticket(id, Number(id.slice(2))), title: "Renamed", updated_at: "2026-11-25T10:01:00Z" }, from: "a", to: "b" },
});

// Each session's client is followed only here, so the other tests start from an empty disk and leave none.
const renderKeptSession = async () => {
  const client = newClient();
  keepAnswers(client);
  const session = await render(
    <QueryClientProvider client={client}>
      <Session />
    </QueryClientProvider>,
  );
  return { client, unmount: session.unmount };
};

describe("a cold start with every answer kept", () => {
  afterAll(emptyPhone);

  test("shows Inbox, Chat, Board and Deploys with no loader before anything answers, and asks for no more than a first start", async () => {
    // Nobody picked a project, so the board opens on the first one.
    useBoardStore.setState({ selectedProjectId: null });
    const first = await renderKeptSession();
    await waitFor(() => expect(first.client.isFetching()).toBe(0));
    const cold = get.mock.calls.map(([path]) => path);
    jest.mocked(AppState.addEventListener).mock.calls.forEach(([, change]) => change("background"));
    await first.unmount();
    first.client.clear();
    get.mockReset().mockReturnValue(new Promise(() => undefined));
    jest.mocked(api.post).mockReset().mockResolvedValue(null);

    await renderKeptSession();

    expect(screen.queryAllByRole("progressbar")).toEqual([]);
    expect(screen.getByText("message 39")).toBeTruthy();
    expect(screen.getAllByText("Ticket 3").length).toBeGreaterThan(0);
    expect(screen.getByText("worker")).toBeTruthy();
    const warm = get.mock.calls.map(([path]) => path);
    expect(new Set(warm).size).toBe(warm.length);
    expect(warm.filter((path) => !cold.includes(path))).toEqual([]);
    expect(warm.length).toBeLessThanOrEqual(cold.length);
    // Done is folded, so nothing asks for the tickets in it.
    expect(warm.filter((path) => path.startsWith("/api/tickets?"))).toEqual(["/api/tickets?project_id=p-1&without=body&open=true"]);
    // Only the server's own answer says which message was last, so the thread isn't marked read yet.
    expect(jest.mocked(api.post).mock.calls.map(([path]) => path).filter((path) => path.endsWith("/read"))).toEqual([]);
  });
});

const readsOfThread = () => jest.mocked(api.post).mock.calls.map(([path]) => path).filter((path) => path === "/api/chat/conversations/c1/read");

// What came since the thread was kept is not on screen until the server answers, so neither a failed read nor a frame marks it read.
test("a kept thread is marked read by the server's answer alone", async () => {
  const THREAD = "/api/chat/conversations/c1/messages?limit=100";
  const first = await renderKeptSession();
  await waitFor(() => expect(first.client.isFetching()).toBe(0));
  jest.mocked(AppState.addEventListener).mock.calls.forEach(([, change]) => change("background"));
  await first.unmount();
  first.client.clear();
  jest.mocked(api.post).mockClear();
  const answer = async (path: string) => responses[path];
  get.mockImplementation(async (path: string) => {
    if (path === THREAD) throw new ApiError(500, null, "failed");
    return answer(path);
  });

  const { client } = await renderKeptSession();
  await waitFor(() => expect(client.isFetching()).toBe(0));
  expect(screen.getByText("message 39")).toBeTruthy();
  expect(readsOfThread()).toEqual([]);
  await act(async () => upsertCachedMessage(client, { ...message(41), author_id: "ana" }));
  expect(readsOfThread()).toEqual([]);

  get.mockImplementation(answer);
  await act(async () => void (await client.refetchQueries({ queryKey: ["getChatMessages", "c1"] })));
  await waitFor(() => expect(client.isFetching()).toBe(0));
  expect(readsOfThread()).toHaveLength(1);
  emptyPhone();
});

describe("requests a session sends", () => {
  // The socket was closed in the background, so any open read may be behind; only the screen in front is worth waiting for.
  test("coming back reads the screen in front alone, and each hidden one once, when it is shown", async () => {
    const client = await renderSession();
    const aboutBefore = jest.mocked(fetchAbout).mock.calls.length;

    const back = await requestsDuring(client, comeBack);

    expect(back.sort()).toEqual(
      [
        "/api/auth/me",
        LANE,
        "/api/notifications?workspace_id=ws-1",
        "/api/notifications/unread-count?workspace_id=ws-1",
        "/api/projects?workspace_id=ws-1",
        "/api/workspaces",
        "/api/workspaces/ws-1/me",
      ].sort(),
    );
    expect(jest.mocked(fetchAbout).mock.calls.length - aboutBefore).toBe(1);
    const shown: Record<string, string[]> = {};
    for (const name of ["chats", "chat", "board", "ticket", "deploys"]) shown[name] = await requestsDuring(client, () => show(name));
    expect(Object.fromEntries(Object.entries(shown).map(([name, gets]) => [name, gets.length]))).toEqual({ chats: 6, chat: 5, board: 8, ticket: 6, deploys: 4 });
    const every = [...back, ...Object.values(shown).flat()];
    expect(new Set(every).size).toBe(every.length);
    expect(every).toHaveLength(36);
    for (const name of ["inbox", "chats", "chat", "board", "ticket", "deploys"]) expect(await requestsDuring(client, () => show(name))).toEqual([]);
  });

  // The board reads the saved views only while one is open; the case above has none.
  test("with a saved view open, coming back to the board also reads the views", async () => {
    useBoardStore.setState({ views: { "p-1": "v-1" } });
    const client = await renderSession();
    show("board");

    expect(await requestsDuring(client, comeBack)).toContain("/api/ticket-views?project_id=p-1");
  });

  // A message's frame writes into the thread without a read, and what was sent before it is still missing.
  test("a hidden screen a frame has reached since the return is still read when it is shown", async () => {
    const client = await renderSession();
    await requestsDuring(client, comeBack);
    await act(async () => upsertCachedMessage(client, { ...message(41), author_id: "ana" }));

    expect(await requestsDuring(client, () => show("chat"))).toContain("/api/chat/conversations/c1/messages?limit=100");
  });

  // Each row reads the viewer, their role and the workspace's people as it mounts, so these must come from the cache.
  test("scrolling a chat thread mounts rows without a request", async () => {
    mockScroll.size = 10;
    const client = await renderSession();
    expect(screen.getByText("message 6")).toBeTruthy();

    const gets = await requestsDuring(client, () => [10, 20, 30].forEach((start) => mockScroll.to(start)));

    expect(screen.queryByText("message 6")).toBeNull();
    expect(screen.getByText("message 35")).toBeTruthy();
    expect(gets).toEqual([]);
  });

  // The frame carries the ticket, so the board and the open ticket take it in place: an agent moving cards costs no download
  // beyond the inbox's lane, whose reasons only the server derives, for the frames that can move a ticket between lanes.
  test.each([
    ["ticket.status_changed", [LANE]],
    ["ticket.updated", []],
    ["ticket.developer_changed", [LANE]],
    ["ticket.due_date_changed", []],
    ["ticket.finished", []],
  ])(
    "%s on a ticket the board shows sends only the lane's request when it moves lanes",
    async (topic, expected) => {
      const client = await renderSession();

      const gets = await requestsDuring(client, () => dispatch(client)(ticketFrame(topic, "t-1")));

      expect(gets).toEqual(expected);
      expect(client.getQueryData<{ title: string }[]>(["getTicketsByProject", "p-1", "open"])?.[0]?.title).toBe("Renamed");
    },
  );

  // No status frame comes with any of these, so the lanes would keep a ticket that closed or miss one that opened.
  test.each([
    ["ticket.merged", { ticket_id: "t-1", into_id: "t-2", project_id: "p-1" }, true],
    ["ticket.unmerged", { ticket_id: "t-1", into_id: "t-2", project_id: "p-1" }, true],
    ["status.updated", { status: { id: "st-1", project_id: "p-1", kind: "done" }, previous_kind: "progress" }, true],
    ["status.updated", { status: { id: "st-1", project_id: "p-1", kind: "done" }, previous_kind: "done" }, false],
    ["status.deleted", { status: { id: "st-1", project_id: "p-1", kind: "done" } }, true],
  ])("%s with %j refetches the lanes: %s", async (topic, payload, moves) => {
    const client = await renderSession();

    const gets = await requestsDuring(client, () => dispatch(client)({ topic, type: "event", payload }));

    expect(gets.includes(LANE)).toBe(moves);
  });

  // The server owns a new ticket's place, so a ticket the list doesn't hold yet refetches that list once.
  test("a frame for a ticket the board doesn't hold yet refetches the board's list, nothing else", async () => {
    const client = await renderSession();

    const gets = await requestsDuring(client, () => dispatch(client)(ticketFrame("ticket.status_changed", "t-9")));

    expect(gets.sort()).toEqual([LANE, "/api/tickets?project_id=p-1&without=body&open=true"].sort());
  });

  const runFrame = (trailId: string, summary = "go test ./...") => ({
    topic: "play.run",
    type: "direct",
    payload: {
      trail_id: trailId, play_id: "pl-1", target_type: "ticket", target_id: "t-1", state: "running", question: null, ended_at: null, last_error: "",
      activity: { kind: "tool_call", call_id: "call-1", tool: "Bash", summary, at: "2026-09-28T10:01:00Z" },
      starter_id: "me", project_id: "p-1", workspace_id: "ws-1",
    },
  });

  // A run sends a frame per step; the open ticket's list writes the step into the run's row instead of downloading the list.
  // The run's first frame counts as a state move, which refetches the lane; a later step in the same state sends nothing.
  test("a step of a run on the open ticket patches its row without a request", async () => {
    const client = await renderSession();
    await requestsDuring(client, () => dispatch(client)(runFrame("r-1")));

    const gets = await requestsDuring(client, () => dispatch(client)(runFrame("r-1", "go vet ./...")));

    expect(gets).toEqual([]);
    expect(screen.getByText("go vet ./...")).toBeTruthy();
  });

  test("a run the open ticket doesn't list yet refetches that ticket's runs, nothing else", async () => {
    const client = await renderSession();

    const gets = await requestsDuring(client, () => dispatch(client)(runFrame("r-2")));

    expect(gets.sort()).toEqual([LANE, "/api/plays/runs?target_type=ticket&target_id=t-1&steps=last"].sort());
  });

  // The board names the play acting on each ticket, so a run that ends takes its name off; its row in the runs list is patched.
  test("a named run ending refetches the board's agents and the lane, nothing else", async () => {
    const client = await renderSession();
    const ended = runFrame("r-1");
    ended.payload.state = "succeeded";

    const gets = await requestsDuring(client, () => dispatch(client)(ended));

    expect(gets.sort()).toEqual([LANE, "/api/plays/runs/active?target_type=ticket&project_id=p-1"].sort());
  });

  // The server sends deploy.updated on every log batch; the frame names its stack, so only that stack's deploys may refetch.
  describe("a deploy frame on s-1", () => {
    const frame = (status: string) => ({ topic: "deploy.updated", type: "event", payload: { id: "dep-1", status, stack_id: "s-1", created_at: "2026-09-28T10:00:00Z" } });
    const NEWEST = "/api/stacks/s-1/deploys?limit=1";
    const saved = responses[NEWEST];
    beforeEach(() => {
      responses[NEWEST] = { items: [{ id: "dep-1", stack_id: "s-1", status: "running", created_at: "2026-09-28T10:00:00Z" }], total: 1, last_healthy: null };
    });
    afterEach(() => {
      responses[NEWEST] = saved;
    });

    test("a log batch, its status unchanged, refetches no stack's deploys", async () => {
      const client = await renderSession();

      const gets = await requestsDuring(client, () => {
        for (let i = 0; i < 10; i++) dispatch(client)(frame("running"));
      });

      expect(gets.filter((path) => path.startsWith("/api/stacks/"))).toEqual([]);
    });

    test("a new status refetches only s-1's newest deploy", async () => {
      const client = await renderSession();

      const gets = await requestsDuring(client, () => dispatch(client)(frame("healthy")));

      expect(gets.filter((path) => path.startsWith("/api/stacks/"))).toEqual([NEWEST]);
    });
  });

  const roleFrame = (roleID: string) => ({
    topic: "access.grant.changed",
    type: "event",
    payload: { resource_type: "project", resource_id: "p-1", target: "role", user_id: "", role_id: roleID },
  });

  // It reached the viewer as someone who manages the project, so only their own permissions refetch.
  test("a grant frame for a role the viewer doesn't hold refetches the viewer's permissions, nothing else", async () => {
    const client = await renderSession();

    const gets = await requestsDuring(client, () => dispatch(client)(roleFrame("r-9")));

    expect(gets).toEqual(["/api/workspaces/ws-1/me"]);
  });

  // The viewer's own access moved, so a project taken away turns its open screens revoked.
  test("a grant frame for a role the viewer holds refetches each open read once", async () => {
    const client = await renderSession();

    const gets = await requestsDuring(client, () => dispatch(client)(roleFrame("r-member")));

    expect(new Set(gets).size).toBe(gets.length);
    expect(gets).toHaveLength(36);
  });

  const unreadPath = "/api/chat/unread?workspace_id=ws-1";
  const readPosts = () => jest.mocked(api.post).mock.calls.filter(([path]) => path === "/api/chat/conversations/c1/read");
  const arrival = (conversationId: string, n: number, members_only = false) => ({
    topic: "chat.message.created",
    type: "event",
    payload: { message: { ...message(n), conversation_id: conversationId, author_id: "ana" }, workspace_id: "ws-1", members_only },
  });

  // The thread's list names each message's ticket, so a thread filed message by message reads no ticket to show its links.
  test("opening a thread whose messages were filed as tickets reads none of the tickets", async () => {
    const THREAD = "/api/chat/conversations/c1/messages?limit=100";
    const saved = responses[THREAD];
    responses[THREAD] = Array.from({ length: 40 }, (_, i) => ({
      ...message(i + 1),
      ...(i >= 20 && { ticket_id: `tk-${i}`, ticket_key: `ACME-${100 + i}`, ticket_title: `Ticket ${100 + i}` }),
    }));
    try {
      await renderSession();

      expect(get.mock.calls.map(([path]) => path).filter((path) => path.startsWith("/api/tickets/tk-"))).toEqual([]);
      expect(screen.getAllByRole("link", { name: /^Ticket ACME-1\d\d / }).length).toBeGreaterThan(0);
    } finally {
      responses[THREAD] = saved;
    }
  });

  // A frame can't name the ticket for every reader of the thread, so a newly filed message refetches its thread once; an edit doesn't.
  test("a message just filed refetches its thread once, and an edit of it nothing", async () => {
    const THREAD = "/api/chat/conversations/c1/messages?limit=100";
    const saved = responses[THREAD];
    const client = await renderSession();
    const filed = { ...message(7), ticket_id: "tk-7" };
    const updated = (m: Message) => ({ topic: "chat.message.updated", type: "event", payload: { message: m, members_only: false } });
    responses[THREAD] = (saved as Message[]).map((m) => (m.id === filed.id ? { ...filed, ticket_key: "ACME-7", ticket_title: "Ticket 7" } : m));
    try {
      const linked = await requestsDuring(client, () => dispatch(client)(updated(filed)));
      const edited = await requestsDuring(client, () => dispatch(client)(updated({ ...filed, body: "edited" })));

      expect(linked).toEqual([THREAD]);
      expect(edited).toEqual([]);
      expect(screen.getByRole("link", { name: "Ticket ACME-7 Ticket 7" })).toBeTruthy();
    } finally {
      responses[THREAD] = saved;
    }
  });

  // A moved ticket's old key may soon name another ticket, so a thread linking it rereads; the unread counts always do,
  // since the ticket's own thread may now count in another workspace.
  test.each([
    ["tk-7", ["/api/chat/conversations/c1/messages?limit=100", unreadPath]],
    ["tk-other", [unreadPath]],
  ])("a ticket moving project (%s) rereads the unread counts and only the threads that link it", async (ticketId, expected) => {
    const THREAD = "/api/chat/conversations/c1/messages?limit=100";
    const saved = responses[THREAD];
    responses[THREAD] = (saved as Message[]).map((m) => (m.id === "m7" ? { ...m, ticket_id: "tk-7", ticket_key: "OLD-4", ticket_title: "Ticket 7" } : m));
    try {
      const client = await renderSession();

      const gets = await requestsDuring(client, () =>
        dispatch(client)({ topic: "ticket.project_changed", type: "event", payload: { ticket_id: ticketId, project_id: "p-2", previous_project_id: "p-1" } }),
      );

      expect(gets.filter((path) => path.startsWith("/api/chat/")).sort()).toEqual(expected);
    } finally {
      responses[THREAD] = saved;
    }
  });

  // The open thread marks itself read on each arrival and that refetches the counts, so the frame needs no refetch of its own.
  test("a message in the open thread renders only its own row and sends one read and one unread fetch", async () => {
    const client = await renderSession();
    const readsBefore = readPosts().length;
    const rendersBefore = mockRenders.messageBody;

    const gets = await requestsDuring(client, () => dispatch(client)(arrival("c1", 41)));

    expect(screen.getByText("message 41")).toBeTruthy();
    expect({ rowRenders: mockRenders.messageBody - rendersBefore, reads: readPosts().length - readsBefore, gets }).toEqual({
      rowRenders: 1,
      reads: 1,
      gets: [unreadPath],
    });
  });

  test("a message in a thread nobody has open refetches the unread counts once and marks nothing read", async () => {
    const client = await renderSession();
    const readsBefore = jest.mocked(api.post).mock.calls.length;
    const rendersBefore = mockRenders.messageBody;

    const gets = await requestsDuring(client, () => dispatch(client)(arrival("c2", 41)));

    expect(gets).toEqual([unreadPath]);
    expect(jest.mocked(api.post).mock.calls.length - readsBefore).toBe(0);
    expect(mockRenders.messageBody - rendersBefore).toBe(0);
  });

  test("a message you send marks the thread read once it is confirmed, not while it is pending", async () => {
    const client = await renderSession();
    const readsBefore = readPosts().length;
    const sent = { ...message(41), author_id: "me", body: "on it" };

    await act(async () => upsertCachedMessage(client, { ...sent, id: "pending-1", pending: true }));
    expect(readPosts().length - readsBefore).toBe(0);

    await act(async () => upsertCachedMessage(client, sent));
    await waitFor(() => expect(client.isFetching()).toBe(0));
    expect(readPosts().length - readsBefore).toBe(1);
  });
});
