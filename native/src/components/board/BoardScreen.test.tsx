import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, userEvent, waitFor } from "@testing-library/react-native";

import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";

import { api } from "@/api/client";
import { BoardScreen } from "@/components/board/BoardScreen";
import { dispatch } from "@/hooks/useLiveEvents";
import type { Project } from "@/models/Project";
import { useBoardStore } from "@/stores/boardStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), patch: jest.fn(), post: jest.fn() } }));

jest.mock("expo-router", () => ({ useRouter: () => ({ push: jest.fn() }) }));

// Jest has no layout pass, so this stand-in renders the header and every row in data order.
jest.mock("@legendapp/list/react-native", () => ({
  LegendList: (props: {
    data: unknown[];
    keyExtractor: (item: unknown) => string;
    renderItem: (info: { item: unknown }) => unknown;
    ListHeaderComponent?: unknown;
  }) => {
    const { Fragment, createElement } = jest.requireActual<typeof import("react")>("react");
    return [
      createElement(Fragment, { key: "header" }, props.ListHeaderComponent as never),
      ...props.data.map((item) => createElement(Fragment, { key: props.keyExtractor(item) }, props.renderItem({ item }) as never)),
    ];
  },
}));

jest.mock("expo-sqlite/kv-store", () => ({
  __esModule: true,
  default: { getItemSync: () => null, setItemSync: jest.fn(), removeItemSync: jest.fn() },
}));

const me = { user: { id: "u1", login: "oscar97", name: "Oscar" } };
const project = { id: "p-1", name: "Nexul", prefix: "NEX" };
const other = { id: "p-2", name: "Website", prefix: "WEB" };
let projects: Project[] = [project];
const writer: MyWorkspaceInfo = { role_name: "Member", permissions: ["tickets:read", "tickets:write"] };
let myRole: MyWorkspaceInfo = writer;
// Deliberately not alphabetical, so a test that passed by accidentally sorting statuses by name would fail here.
const statuses = [
  { id: "st-todo", name: "Todo", position: 0, kind: "backlog" },
  { id: "st-doing", name: "Doing", position: 0, kind: "progress" },
  { id: "st-shipped", name: "Shipped", position: 0, kind: "done" },
];
const tickets = [
  { id: "t-1", project_id: "p-1", type_id: "", title: "Fix login", status: "st-todo", position: 0, number: 12, developer: "oscar97", tester: "", labels: null },
  { id: "t-2", project_id: "p-1", type_id: "", title: "Add board", status: "st-doing", position: 0, number: 13, developer: "someone-else", developer_id: "u2", tester: "Oscar97", tester_id: "u1", labels: null },
  { id: "t-3", project_id: "p-1", type_id: "", title: "Ship it", status: "st-shipped", position: 0, number: 14, developer: "", tester: "", labels: null },
];

let boardTickets: typeof tickets = tickets;
let subProgress: object = {};
let views: object[] | Promise<object[]> = [];
let blockers: object = {};
let proven: object = {};
let agents: object = {};
let categories: object[] | Promise<object[]> = [];

const mockGet = (url: string) => {
  if (url === "/api/workspaces") return Promise.resolve([{ id: "ws-1" }]);
  if (url.startsWith("/api/auth/me")) return Promise.resolve(me);
  if (url === "/api/workspaces/ws-1/me") return Promise.resolve(myRole);
  if (url.startsWith("/api/projects")) return Promise.resolve(projects);
  if (url.startsWith("/api/statuses")) return Promise.resolve(statuses);
  if (url === "/api/tickets/sub-progress") return Promise.resolve(subProgress);
  if (url === "/api/tickets/blockers") return Promise.resolve(blockers);
  if (url === "/api/tickets/evidence?project_id=p-1") return Promise.resolve(proven);
  if (url === "/api/plays/runs/active?target_type=ticket&project_id=p-1") return Promise.resolve(agents);
  if (url.startsWith("/api/ticket-views")) return Promise.resolve(views);
  if (url.startsWith("/api/tickets")) return Promise.resolve(boardTickets);
  if (url.startsWith("/api/ticket-types")) return Promise.resolve([]);
  if (url === "/api/categories?project_id=p-1") return Promise.resolve(categories);
  throw new Error(`unexpected GET ${url}`);
};

const renderScreen = async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await render(
    <QueryClientProvider client={client}>
      <BoardScreen />
    </QueryClientProvider>,
  );
  return client;
};

beforeEach(() => {
  projects = [project];
  myRole = writer;
  boardTickets = tickets;
  subProgress = {};
  views = [];
  blockers = {};
  proven = {};
  agents = {};
  categories = [];
  useBoardStore.setState({ selectedProjectId: null, folds: {}, views: {} });
  jest.mocked(api.get).mockReset().mockImplementation(mockGet);
});


beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

describe("BoardScreen", () => {
  test("shows the open tickets while the done ones are on their way, and counts nothing it doesn't hold", async () => {
    let bringDone: () => void = () => undefined;
    const done = new Promise<void>((resolve) => { bringDone = resolve; });
    jest.mocked(api.get).mockImplementation(async (url) => {
      if (!url.startsWith("/api/tickets?")) return mockGet(url);
      if (url.includes("open=true")) return tickets.slice(0, 2);
      await done;
      return tickets;
    });
    await renderScreen();

    expect(await screen.findByText("Fix login")).toBeTruthy();
    expect(screen.getByText("2 open tickets")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Shipped, tickets loading" })).toBeTruthy();
    expect(screen.getByLabelText(/Tickets by stage: .*Done loading/)).toBeTruthy();

    await act(async () => bringDone());
    expect(await screen.findByRole("button", { name: "Shipped, 1 ticket" })).toBeTruthy();
    expect(screen.getByText("3 tickets")).toBeTruthy();
  });

  test("a proven ticket's row carries the shield, and says so in its name", async () => {
    proven = { "t-1": true };
    await renderScreen();

    // The proven set is read only once the board has rendered, one read after the rows, so each wait gets its own budget.
    expect(await screen.findByRole("button", { name: "NEX-13 Add board" })).toBeTruthy();
    expect(await screen.findByRole("button", { name: /^NEX-12 Fix login, Proven: checks pass/ })).toBeTruthy();
  });

  test("a play assigned from anywhere is named on its row once its queue frame arrives", async () => {
    const client = await renderScreen();
    expect(await screen.findByRole("button", { name: "NEX-12 Fix login" })).toBeTruthy();

    agents = { play_labels: { "t-1": "Implement" } };
    await act(async () =>
      dispatch(client)({ topic: "play.queued", type: "event", payload: { target_type: "ticket", target_id: "t-1", project_id: "p-1" } as never }),
    );

    expect(await screen.findByRole("button", { name: "NEX-12 Fix login, Agent Implement" })).toBeTruthy();
    expect(screen.getByText("Implement")).toBeTruthy();
  });

  test("an open view keeps only its tickets, and shows none of them until the blockers it asks for arrive", async () => {
    const filter = { category_id: null, status_ids: ["st-todo", "st-doing"], labels: [], type_id: "", developers: [], unblocked: true, search: "", priorities: [] };
    views = [{ id: "v-1", project_id: "p-1", name: "Ready", filter, mine: false, shared: true }];
    let arrive: (value: object) => void = () => {};
    blockers = new Promise((resolve) => (arrive = resolve));
    useBoardStore.setState({ views: { "p-1": "v-1" } });
    await renderScreen();

    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/tickets/blockers"));
    expect(screen.queryByText("Add board")).toBeNull();
    expect(screen.queryByText("Fix login")).toBeNull();

    await act(async () => arrive({ "t-2": [{ id: "t-9" }] }));

    expect(await screen.findByRole("button", { name: "View: Ready" })).toBeTruthy();
    expect(screen.getByText("Fix login")).toBeTruthy();
    expect(screen.queryByText("Add board")).toBeNull();
    expect(screen.queryByText("Ship it")).toBeNull();
    expect(screen.getByText("1 ticket")).toBeTruthy();
    expect(screen.getByLabelText("Tickets by stage: Backlog 1, Progress 0, Done 0")).toBeTruthy();
  });

  test("a view whose column was deleted says so instead of an empty board, and leads back to every ticket", async () => {
    const filter = { category_id: null, status_ids: ["st-gone"], labels: [], type_id: "", developers: [], unblocked: false, search: "", priorities: [] };
    views = [{ id: "v-1", project_id: "p-1", name: "Old", filter, mine: false, shared: true }];
    useBoardStore.setState({ views: { "p-1": "v-1" } });
    await renderScreen();

    expect(await screen.findByText("Deleted column")).toBeTruthy();
    expect(screen.queryByText("Fix login")).toBeNull();

    await userEvent.setup().press(screen.getByRole("button", { name: "Show all tickets" }));

    expect(await screen.findByText("Fix login")).toBeTruthy();
    expect(screen.queryByText("Deleted column")).toBeNull();
  });

  test("a cold start with a view open shows no rows until the views arrive", async () => {
    let arrive: (value: object[]) => void = () => {};
    views = new Promise((resolve) => (arrive = resolve));
    useBoardStore.setState({ views: { "p-1": "v-1" } });
    await renderScreen();

    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/ticket-views?project_id=p-1"));
    expect(screen.queryByText("Add board")).toBeNull();

    const filter = { category_id: null, status_ids: ["st-todo"], labels: [], type_id: "", developers: [], unblocked: false, search: "", priorities: [] };
    await act(async () => arrive([{ id: "v-1", project_id: "p-1", name: "Todo", filter, mine: true, shared: false }]));

    expect(await screen.findByText("Fix login")).toBeTruthy();
    expect(screen.queryByText("Add board")).toBeNull();
  });

  test("a view deleted on the web reads as none, so the board shows every ticket", async () => {
    useBoardStore.setState({ views: { "p-1": "v-gone" } });
    await renderScreen();

    expect(await screen.findByRole("button", { name: "Views" })).toBeTruthy();
    expect(screen.getByText("Add board")).toBeTruthy();
    expect(screen.getByText("3 tickets")).toBeTruthy();
    expect(screen.getByLabelText("Tickets by stage: Backlog 1, Progress 1, Done 1")).toBeTruthy();
  });

  test("sections render in the project's status order", async () => {
    await renderScreen();
    await screen.findByText("Fix login");

    const tree = JSON.stringify(screen.toJSON());
    const todo = tree.indexOf("Todo");
    const doing = tree.indexOf("Doing");
    const shipped = tree.indexOf("Shipped");
    expect(todo).toBeGreaterThan(-1);
    expect(todo).toBeLessThan(doing);
    expect(doing).toBeLessThan(shipped);
  });

  test("a card's Move to action changes its column, the same move a drop makes", async () => {
    jest.mocked(api.patch).mockResolvedValue({});
    await renderScreen();
    const card = await screen.findByRole("button", { name: "NEX-12 Fix login" });

    expect(card.props.accessibilityActions.map((a: { label: string }) => a.label)).toEqual(["Move to Doing", "Move to Shipped"]);
    await act(() => fireEvent(card, "accessibilityAction", { nativeEvent: { actionName: "st-shipped" } }));

    expect(api.patch).toHaveBeenCalledWith("/api/tickets/t-1/status", { status: "st-shipped" }, 15_000);
  });

  test("a move the server never answered puts the card back and says it may not have saved", async () => {
    jest.mocked(api.patch).mockRejectedValue(new Error("The server didn't answer in time, so this may not have saved. Check, then try again."));
    await renderScreen();
    const card = await screen.findByRole("button", { name: "NEX-12 Fix login" });

    await act(() => fireEvent(card, "accessibilityAction", { nativeEvent: { actionName: "st-shipped" } }));

    expect(await screen.findByText("The server didn't answer in time, so this may not have saved. Check, then try again.")).toBeTruthy();
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "NEX-12 Fix login" }).props.accessibilityActions.map((a: { label: string }) => a.label)).toEqual([
        "Move to Doing",
        "Move to Shipped",
      ]),
    );
  });

  test.each([
    ["a role that can write tickets", writer, ["Move to Doing", "Move to Shipped"]],
    ["a read-only role", { role_name: "Client", permissions: ["tickets:read"] }, []],
    ["a read-only role that shows locked actions", { role_name: "Client", permissions: ["tickets:read"], show_locked_actions: true }, []],
  ])("a card offers its moves to %s", async (_name, role, moves) => {
    myRole = role;
    await renderScreen();
    const card = await screen.findByRole("button", { name: "NEX-12 Fix login" });
    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/workspaces/ws-1/me"));
    await act(async () => {});

    expect(screen.getByRole("button", { name: "NEX-12 Fix login" }).props.accessibilityActions.map((a: { label: string }) => a.label)).toEqual(moves);
    expect(card).toBeTruthy();
  });

  // t-1 names the viewer by login, as a server without ids does; t-2 by id, beside a login in another case.
  test("Only mine hides tickets where the viewer holds neither role", async () => {
    await renderScreen();
    await screen.findByText("Fix login");
    await userEvent.setup().press(screen.getByRole("button", { name: "Shipped, 1 ticket" }));
    expect(screen.getByText("Add board")).toBeTruthy();
    expect(screen.getByText("Ship it")).toBeTruthy();

    await userEvent.setup().press(screen.getByRole("switch", { name: "Only my tickets" }));

    expect(screen.getByText("Fix login")).toBeTruthy();
    expect(screen.getByText("Add board")).toBeTruthy();
    expect(screen.queryByText("Ship it")).toBeNull();
  });

  test("a done status starts folded, and the fold a tap sets is remembered for that project", async () => {
    await renderScreen();
    await screen.findByText("Fix login");
    expect(screen.queryByText("Ship it")).toBeNull();

    const user = userEvent.setup();
    await user.press(screen.getByRole("button", { name: "Shipped, 1 ticket" }));
    expect(screen.getByText("Ship it")).toBeTruthy();
    await user.press(screen.getByRole("button", { name: "Todo, 1 ticket" }));
    expect(screen.queryByText("Fix login")).toBeNull();

    expect(useBoardStore.getState().folds).toEqual({ "p-1": { "st-shipped": false, "st-todo": true } });
  });

  test("a picked project taken away while open turns revoked instead of showing another project's board", async () => {
    projects = [project, other];
    useBoardStore.setState({ selectedProjectId: "p-1" });
    const client = await renderScreen();
    await screen.findByText("Fix login");
    expect(screen.getByText("Nexul")).toBeTruthy();

    projects = [other];
    await act(() => client.invalidateQueries());

    expect(await screen.findByText("You no longer have access to this project")).toBeTruthy();
    expect(screen.getByText("Board")).toBeTruthy();
    expect(screen.queryByText("Website")).toBeNull();
    expect(screen.queryByText("Fix login")).toBeNull();
  });

  test("a remembered pick the viewer never saw here falls back to the first project, not the revoked state", async () => {
    useBoardStore.setState({ selectedProjectId: "p-gone" });
    await renderScreen();

    expect(await screen.findByText("Fix login")).toBeTruthy();
    expect(screen.getByText("Nexul")).toBeTruthy();
    expect(screen.queryByText("You no longer have access to this project")).toBeNull();
  });

  test.each([
    { picked: "p-1", shows: "Fix login" },
    { picked: "p-2", shows: "This page doesn't exist" },
  ])("a member's board on $picked follows what they hold in that project", async ({ picked, shows }) => {
    projects = [project, other];
    myRole = {
      role_name: "Member",
      permissions: [],
      projects: [
        { project_id: "p-1", actions: ["tickets:read"] },
        { project_id: "p-2", actions: ["docs:read"] },
      ],
    };
    useBoardStore.setState({ selectedProjectId: picked });
    await renderScreen();

    expect(await screen.findByText(shows)).toBeTruthy();
  });

  test("a row names Urgent and High in its mark, and the other levels add nothing", async () => {
    boardTickets = [
      { ...tickets[0]!, id: "t-u", number: 1, title: "Urgent one", priority: "urgent" },
      { ...tickets[0]!, id: "t-h", number: 2, title: "High one", priority: "high" },
      { ...tickets[0]!, id: "t-n", number: 3, title: "Normal one", priority: "normal" },
      { ...tickets[0]!, id: "t-l", number: 4, title: "Low one", priority: "low" },
      { ...tickets[0]!, id: "t-0", number: 5, title: "Unset one" },
    ] as typeof tickets;
    await renderScreen();
    await screen.findByText("Urgent one");

    expect(screen.getByRole("button", { name: "NEX-1 Urgent one, Urgent priority" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "NEX-2 High one, High priority" })).toBeTruthy();
    expect(screen.getAllByLabelText(/^(Urgent|High) priority$/)).toHaveLength(2);
    expect(screen.getByRole("button", { name: "NEX-3 Normal one" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "NEX-4 Low one" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "NEX-5 Unset one" })).toBeTruthy();
  });

  test("a parent row counts its done sub-tickets, and a row with none shows no count", async () => {
    subProgress = { "t-1": { done: 2, total: 3 } };
    await renderScreen();

    // Sub-ticket counts are read only once the board has rendered, so the row is awaited first.
    expect(await screen.findByRole("button", { name: "NEX-13 Add board" })).toBeTruthy();
    expect(await screen.findByRole("button", { name: "NEX-12 Fix login, 2 of 3 sub-tickets done" })).toBeTruthy();
    expect(screen.getByText("2/3")).toBeTruthy();
    expect(screen.getByRole("button", { name: "NEX-13 Add board" })).toBeTruthy();
  });

  test("draws each label's dot in its configured color, fetched once for the whole board", async () => {
    boardTickets = tickets.map((t, i) => ({ ...t, labels: [["frontend", "backend"], ["frontend"], ["docs"]][i] ?? null })) as unknown as typeof tickets;
    jest.mocked(api.post).mockReset().mockResolvedValue({ frontend: "#0fb5ae", backend: "cyan" });

    await renderScreen();
    await waitFor(() => expect(JSON.stringify(screen.toJSON())).toContain('"backgroundColor":"#0fb5ae"'));

    expect(api.post).toHaveBeenCalledTimes(1);
    expect(api.post).toHaveBeenCalledWith("/api/tickets/labels/colors", { project_id: "p-1", labels: ["backend", "docs", "frontend"] });
  });
});

describe("BoardScreen cycles", () => {
  // Noon, so no day turns while a test runs. Days are UTC, the day the board and the server read a cycle by.
  beforeEach(() => void jest.useFakeTimers({ now: new Date("2026-11-04T12:00:00Z"), advanceTimers: true }));
  afterEach(() => void jest.useRealTimers());

  const day = (offset: number) => new Date(Date.now() + offset * 86_400_000).toISOString().slice(0, 10);
  const sprint = (starts: number, ends: number) => ({ id: "c-1", project_id: "p-1", name: "Sprint 12", starts_on: day(starts), ends_on: day(ends) });
  const inSprint = (ids: string[]) => tickets.map((t) => (ids.includes(t.id) ? { ...t, category_id: "c-1" } : t));

  test("a failed categories read leaves the board without a cycle line or a Current cycle toggle", async () => {
    categories = Promise.reject(new Error("categories down"));
    await renderScreen();

    expect(await screen.findByText("Fix login")).toBeTruthy();
    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/categories?project_id=p-1"));
    expect(screen.queryByText("Sprint 12")).toBeNull();
    expect(screen.queryByRole("switch", { name: "Only the current cycle" })).toBeNull();
  });

  test("categories without dates show no cycle line and no Current cycle toggle", async () => {
    categories = [{ id: "c-2", project_id: "p-1", name: "Backend", starts_on: "", ends_on: "" }];
    await renderScreen();

    expect(await screen.findByText("Fix login")).toBeTruthy();
    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/categories?project_id=p-1"));
    expect(screen.queryByRole("switch", { name: "Only the current cycle" })).toBeNull();
  });

  test("the running cycle shows its days, the days left and its done count", async () => {
    categories = [sprint(-4, 3)];
    boardTickets = inSprint(["t-2", "t-3"]);
    await renderScreen();

    expect(await screen.findByText("Sprint 12")).toBeTruthy();
    expect(screen.getByText("3 days left · 1/2 done")).toBeTruthy();
  });

  test("a cycle yet to start says when", async () => {
    categories = [sprint(2, 15)];
    await renderScreen();

    expect(await screen.findByText("Starts in 2 days")).toBeTruthy();
    expect(screen.queryByText(/done/)).toBeNull();
  });

  test("Current cycle keeps only the running cycle's tickets in the rows, and the header count stays the board's", async () => {
    categories = [sprint(-4, 3)];
    boardTickets = inSprint(["t-2"]);
    await renderScreen();
    await screen.findByText("Fix login");

    await userEvent.setup().press(await screen.findByRole("switch", { name: "Only the current cycle" }));

    expect(screen.queryByText("Fix login")).toBeNull();
    expect(screen.getByText("Add board")).toBeTruthy();
    expect(screen.getByText("3 tickets")).toBeTruthy();
  });
});
