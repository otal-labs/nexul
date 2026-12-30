import { QueryClient, QueryClientProvider, notifyManager } from "@tanstack/react-query";
import { act, fireEvent, render, screen, userEvent, waitFor } from "@testing-library/react-native";
import type { ReactNode } from "react";

import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";
import type { TicketClaim } from "@nexul/client-core/ticketClaim";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { StatusPickerScreen } from "@/components/board/StatusPickerScreen";
import { TicketScreen } from "@/components/board/TicketScreen";
import { getChatConversationsKey } from "@/hooks/ChatHooks";
import { getProjectsKey } from "@/hooks/ProjectHooks";
import { getTicketsByProjectKey } from "@/hooks/TicketHooks";
import { dispatch } from "@/hooks/useLiveEvents";
import { useWorkspaceStore } from "@/stores/workspaceStore";

// The shared renderer pulls in the app query client and native markdown; the ticket screen only needs the body text.
jest.mock("@/components/chat/MessageBody", () => {
  const { Text } = jest.requireActual("react-native");
  return { MessageBody: ({ body, onTaskPress }: { body: string; onTaskPress?: unknown }) => <Text onTaskPress={onTaskPress}>{body}</Text> };
});
jest.mock("@/api/client", () => ({ api: { get: jest.fn(), patch: jest.fn(), post: jest.fn() } }));

const mockPush = jest.fn();
const mockBack = jest.fn();
let mockParams: Record<string, string>;
jest.mock("expo-router", () => ({
  useRouter: () => ({ push: mockPush, back: mockBack }),
  useLocalSearchParams: () => mockParams,
  useNavigation: () => ({ isFocused: () => true }),
}));

const me = { user: { id: "u1", login: "oscar", name: "Oscar" } };
const project = { id: "p-1", name: "Nexul", prefix: "NEX" };
const statuses = [
  { id: "st-open", name: "Open", position: 0, kind: "backlog" },
  { id: "st-test", name: "QA", position: 0, kind: "testing" },
];
const ticketTypes = [{ id: "ty-1", name: "bug", color: "" }];
const ticket = {
  id: "t-1",
  updated_at: "2026-12-19T10:00:00Z",
  project_id: "p-1",
  type_id: "ty-1",
  title: "Fix login",
  body: "Steps to repro the bug.",
  status: "st-open",
  position: 0,
  number: 12,
  developer: "",
  tester: "",
  labels: null,
  priority: "high",
};
let currentTicket: typeof ticket & { claim?: TicketClaim } = ticket;
const noEvidence = { heads: [], checks: [], tests: [], reports: [], proven: false };
let evidence: object = noEvidence;
const noLinks = { parent: null, children: [] };
let links: object = noLinks;
let myRole: MyWorkspaceInfo;
let target: () => Promise<object>;
notifyManager.setScheduler((callback) => callback());

const mockGet = (url: string) => {
  if (url === "/api/workspaces") return Promise.resolve([{ id: "ws-1" }]);
  if (url.startsWith("/api/auth/me")) return Promise.resolve(me);
  if (url === "/api/workspaces/ws-1/me") return Promise.resolve(myRole);
  if (url === "/api/tickets/t-1") return Promise.resolve(currentTicket);
  if (url === "/api/tickets/t-1/ticket-links") return Promise.resolve(links);
  if (url === "/api/tickets/t-1/evidence") return Promise.resolve(evidence);
  if (url === "/api/tickets/t-1/test-target") return target();
  if (url.startsWith("/api/projects/")) return Promise.resolve(project);
  if (url.startsWith("/api/statuses")) return Promise.resolve(statuses);
  if (url.startsWith("/api/ticket-types")) return Promise.resolve(ticketTypes);
  if (url.startsWith("/api/chat/conversations/c-7/messages")) return Promise.resolve([]);
  throw new Error(`unexpected GET ${url}`);
};

// A sheet open over the ticket shares its cache, as on the phone.
const renderScreen = async (sheet: ReactNode = null, client = new QueryClient({ defaultOptions: { queries: { retry: false } } })) => {
  await render(
    <QueryClientProvider client={client}>
      <TicketScreen />
      {sheet}
    </QueryClientProvider>,
  );
  return client;
};

const openEvidence = async () => userEvent.setup().press(await screen.findByRole("button", { name: /^Evidence, / }));

beforeEach(() => {
  currentTicket = ticket;
  links = noLinks;
  evidence = noEvidence;
  target = () => Promise.resolve({ url: "" });
  myRole = { role_name: "Developer", permissions: ["tickets:write"], show_locked_actions: false };
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  jest.mocked(api.get).mockReset().mockImplementation(mockGet);
  jest.mocked(api.patch).mockReset();
  jest.mocked(api.post).mockReset();
  mockPush.mockReset();
  mockBack.mockReset();
  mockParams = { id: "t-1" };
});

describe("Message the thread", () => {
  // The thread's own screen makes the thread, so the tap posts nothing and moves at once.
  test.each([
    ["one the phone knows", [{ id: "c-7", ticket_id: "t-1" }], { id: "c-7" }],
    ["one it doesn't", [], { id: "new", ticket: "t-1" }],
  ])("opens %s before the server answers anything", async (_case, conversations, params) => {
    const client = await renderScreen();
    await screen.findByText("Fix login");
    client.setQueryData([getChatConversationsKey, "ws-1"], conversations);

    await fireEvent.press(screen.getByRole("button", { name: "Message the thread" }));

    expect(mockPush).toHaveBeenCalledWith({ pathname: "/chat/[id]", params }, { withAnchor: true });
    expect(api.post).not.toHaveBeenCalled();
  });
});

describe("TicketScreen", () => {
  test("renders the ticket's id, title, status, type, and assignees", async () => {
    await renderScreen();

    await screen.findByText("Fix login");
    expect(screen.getByText("NEX-12")).toBeTruthy();
    expect(screen.getByText("Open")).toBeTruthy();
    expect(screen.getByText("bug")).toBeTruthy();
    expect(screen.queryByLabelText(/^(Developer|Tester), /)).toBeNull();
  });

  test.each([
    ["hides every write from a read-only role", { permissions: ["tickets:read"], show_locked_actions: false }, undefined, undefined, undefined],
    [
      "locks every write for a read-only role that shows locked actions",
      { permissions: ["tickets:read"], show_locked_actions: true },
      "Your role can't change a ticket's status",
      "Your role can't assign tickets",
      "Your role can't set a ticket's priority",
    ],
  ])("%s", async (_name, role, statusHint, assignHint, priorityHint) => {
    myRole = { role_name: "Client", ...role };
    await renderScreen();
    await screen.findByText("Fix login");
    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/workspaces/ws-1/me"));
    await act(async () => {});

    const status = screen.queryByRole("button", { name: /^Status, Open/ });
    const assign = screen.queryByRole("button", { name: "Assign to me" });
    const priority = screen.queryByRole("button", { name: /^Priority, High/ });
    expect(status === null).toBe(statusHint === undefined);
    expect(priority === null).toBe(priorityHint === undefined);
    expect(priority?.props.accessibilityHint).toBe(priorityHint);
    expect(assign === null).toBe(assignHint === undefined);
    expect(status?.props.accessibilityHint).toBe(statusHint);
    expect(assign?.props.accessibilityHint).toBe(assignHint);
    expect(screen.queryByRole("button", { name: "More for this ticket" }) === null).toBe(statusHint === undefined);
    expect(screen.getByLabelText(/^Status, Open/)).toBeTruthy();
  });

  test("Assign to me sets the viewer as developer", async () => {
    jest.mocked(api.patch).mockResolvedValue({ ...ticket, developer: "oscar" });
    await renderScreen();
    await screen.findByText("Fix login");

    await userEvent.setup().press(await screen.findByRole("button", { name: "Assign to me" }));

    expect(api.patch).toHaveBeenCalledWith("/api/tickets/t-1/developer", { login: "oscar" }, 15_000);
  });

  test("a status refused after its sheet closed goes back, and the ticket says why", async () => {
    let refuse: (error: Error) => void = () => undefined;
    jest.mocked(api.patch).mockReturnValue(new Promise((_, reject) => (refuse = reject)));
    mockParams = { id: "t-1", ticketId: "t-1", projectId: "p-1", currentStatusId: "st-open" };
    await renderScreen(<StatusPickerScreen />);
    expect(await screen.findByLabelText(/^Status, Open/)).toBeTruthy();

    await userEvent.setup().press(await screen.findByRole("radio", { name: "QA" }));
    expect(mockBack).toHaveBeenCalled();
    expect(screen.getByLabelText(/^Status, QA/)).toBeTruthy();

    await act(async () => refuse(new ApiError(403, { message: "Only its developer may move it" }, "PATCH failed: 403")));
    expect(await screen.findByText("Only its developer may move it")).toBeTruthy();
    expect(screen.getByLabelText(/^Status, Open/)).toBeTruthy();
  });

  test("a ticket the board holds shows its title while its own read is out, and none of its words", async () => {
    jest.mocked(api.get).mockImplementation((url: string) => (url === "/api/tickets/t-1" ? new Promise(() => undefined) : mockGet(url)));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    client.setQueryData([getTicketsByProjectKey, "p-1"], [{ ...ticket, body: "" }]);
    await renderScreen(null, client);

    expect(screen.getByText("Fix login")).toBeTruthy();
    expect(screen.getByRole("progressbar", { name: "Loading the description" })).toBeTruthy();
  });

  test("the plays a ticket offers are read only once their sheet is opened", async () => {
    myRole = { role_name: "Developer", permissions: ["tickets:write", "plays:run"], show_locked_actions: false };
    await renderScreen();

    await userEvent.setup().press(await screen.findByRole("button", { name: "Run a play" }));

    expect(mockPush).toHaveBeenCalledWith({ pathname: "/board/ticket-plays", params: { ticketId: "t-1", projectId: "p-1", stage: "backlog" } });
    expect(jest.mocked(api.get).mock.calls.filter(([url]) => url.includes("/plays/applicable"))).toEqual([]);
  });

  test("Assign to me is hidden when the viewer is already the developer", async () => {
    currentTicket = { ...ticket, developer: "oscar" };
    await renderScreen();
    await screen.findByText("Fix login");
    await screen.findByText("oscar");

    await waitFor(() => expect(screen.queryByRole("button", { name: "Assign to me" })).toBeNull());
  });

  test("shows the parent and the sub-tickets with how many are done, and a tap opens one", async () => {
    const linked = (id: string, number: number, title: string, done: boolean) => ({ id, project_id: "p-1", prefix: "NEX", number, title, status: "st-open", done, finished: false });
    links = { parent: linked("t-0", 3, "Sign-in epic", false), children: [linked("t-2", 13, "Add a reset link", true), linked("t-3", 14, "Lock after five tries", false)] };
    await renderScreen();

    expect(await screen.findByText("1 of 2 done")).toBeTruthy();
    expect(screen.getByText("Sub-tickets")).toBeTruthy();
    expect(screen.getByText("Parent")).toBeTruthy();
    expect(screen.getByRole("link", { name: "NEX-3 Sign-in epic, Not done" })).toBeTruthy();
    expect(screen.getByRole("link", { name: "NEX-13 Add a reset link, Done" })).toBeTruthy();

    await userEvent.setup().press(screen.getByRole("link", { name: "NEX-14 Lock after five tries, Not done" }));

    expect(mockPush).toHaveBeenCalledWith("/board/ticket/t-3");
  });

  test("a ticked box saves from the copy shown", async () => {
    const body = "## Definition of done\n\n- [x] Tests added\n- [ ] Guide page updated";
    currentTicket = { ...ticket, body };
    jest.mocked(api.patch).mockResolvedValue({ ...currentTicket, body: body.replace("- [ ] Guide", "- [x] Guide"), updated_at: "2026-12-19T10:01:00Z" });
    await renderScreen();

    await waitFor(() => expect(screen.getByText(body).props.onTaskPress).toBeDefined());
    await act(async () => fireEvent(screen.getByText(body), "taskPress", 1, "Guide page updated"));

    expect(api.patch).toHaveBeenCalledWith("/api/tickets/t-1", {
      title: "Fix login",
      body: body.replace("- [ ] Guide", "- [x] Guide"),
      expected_updated_at: "2026-12-19T10:00:00Z",
    });
  });

  test("a box ticked after somebody dragged the ticket on the board is saved", async () => {
    const body = "- [ ] Tests added";
    currentTicket = { ...ticket, body };
    // The server refuses a save made on an older read than what it holds (ADR 0269).
    jest.mocked(api.patch).mockImplementation(async (_url, sent) => {
      const { expected_updated_at, body: saved } = sent as { expected_updated_at: string; body: string };
      if (expected_updated_at < currentTicket.updated_at) throw new ApiError(409, "conflict", "saved after you read it");
      currentTicket = { ...currentTicket, body: saved, updated_at: "2026-12-19T10:06:00Z" };
      return currentTicket;
    });
    const client = await renderScreen();
    await waitFor(() => expect(screen.getByText(body).props.onTaskPress).toBeDefined());

    currentTicket = { ...currentTicket, position: 3, updated_at: "2026-12-19T10:05:00Z" };
    const { project_id, status, position, updated_at } = currentTicket;
    await act(async () => dispatch(client)({ topic: "ticket.position_changed", type: "event", payload: { ticket_id: "t-1", project_id, status, category_id: "", position, revision: 2, updated_at } }));
    await act(async () => fireEvent(screen.getByText(body), "taskPress", 0, "Tests added"));

    expect(await screen.findByText("- [x] Tests added")).toBeTruthy();
    expect(currentTicket.body).toBe("- [x] Tests added");
  });

  test("a role that can't write the ticket can't tick", async () => {
    myRole = { role_name: "Client", permissions: ["tickets:read"], show_locked_actions: false };
    currentTicket = { ...ticket, body: "- [ ] Tests added" };
    await renderScreen();
    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/workspaces/ws-1/me"));
    await act(async () => {});

    expect(screen.getByText("- [ ] Tests added").props.onTaskPress).toBeUndefined();
  });

  test("evidence lists checks, the test, the note and the Definition of done, and greys the test and note once the head moves", async () => {
    const onHead = { heads: ["abc1234def"], stale: false, attachments: [], created_at: "2026-12-19T09:00:00Z", passed: true, author: "alice", message_id: "m-1" };
    const shown = (stale: boolean, proven: boolean) => ({
      heads: stale ? ["fff9999aaa"] : ["abc1234def"],
      checks: [{ owner: "acme", repo: "shop", number: 7, state: stale ? "pending" : "passing", head_sha: stale ? "fff9999aaa" : "abc1234def" }],
      test: { ...onHead, id: "r-1", kind: "test", by_agent: true, summary: "", stale },
      note: { ...onHead, id: "n-1", kind: "note", by_agent: true, summary: "Added the reset link", stale },
      checklist: { done: 2, total: 2 },
      proven,
      tests: [],
      reports: [],
    });
    evidence = shown(false, true);
    const client = await renderScreen();

    expect(await screen.findByRole("link", { name: "Open acme/shop#7, Checks passing" })).toBeTruthy();
    await userEvent.setup().press(screen.getByRole("button", { name: /^Evidence, Proven/ }));
    expect(screen.getByText("Added the reset link")).toBeTruthy();
    expect(screen.getByText("2 of 2 ticked")).toBeTruthy();
    expect(screen.queryByText("older commit")).toBeNull();

    evidence = shown(true, false);
    await act(() => client.invalidateQueries({ queryKey: ["getTicketEvidence", "t-1"] }));

    expect(await screen.findAllByText("older commit")).toHaveLength(2);
    expect(screen.getByRole("button", { name: "Evidence, Passed on an older commit · 2 of 2 ticked" })).toBeTruthy();
  });

  test("the test history reads each result's note as the web does, markdown and all", async () => {
    const failed = (id: string, actual: string) => ({
      id,
      kind: "test",
      passed: false,
      by_agent: false,
      author: "alice",
      summary: "",
      heads: [],
      stale: false,
      attachments: [],
      created_at: "2026-12-19T09:00:00Z",
      note: `**Steps to reproduce**\nSend the alert\n**Actual result**\n${actual}`,
    });
    const tests = [failed("r-2", "still 9 rows"), failed("r-1", "9 rows")];
    evidence = { ...noEvidence, test: tests[0], tests };
    await renderScreen();
    await openEvidence();

    expect(await screen.findByText("Test history")).toBeTruthy();
    expect(screen.getAllByText("Steps to reproduce")).toHaveLength(2);
    expect(screen.getByText("still 9 rows")).toBeTruthy();
    expect(screen.queryByText(/\*\*/)).toBeNull();
  });

  const labelled = { id: "r-1", kind: "test", passed: false, by_agent: false, author: "alice", summary: "", heads: [], stale: false, attachments: [], created_at: "2026-12-19T09:00:00Z", classification: "flaky" };

  test("a failed result's label opens the picker for that result", async () => {
    evidence = { ...noEvidence, test: labelled, tests: [labelled] };
    await renderScreen();
    await openEvidence();

    await userEvent.setup().press((await screen.findAllByRole("button", { name: "Why it failed, Flaky. Change" }))[0]!);

    expect(mockPush).toHaveBeenCalledWith({ pathname: "/board/failure-label", params: { ticketId: ticket.id, resultId: "r-1" } });
  });

  test("a read-only role reads a failed result's label without a picker", async () => {
    myRole = { role_name: "Viewer", permissions: ["tickets:read"], show_locked_actions: false };
    evidence = { ...noEvidence, test: labelled, tests: [labelled] };
    await renderScreen();
    await openEvidence();

    expect(await screen.findByText("Flaky")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Why it failed/ })).toBeNull();
  });

  test("a testing ticket whose target can't be read says so, and one with no safe target never offers production", async () => {
    currentTicket = { ...ticket, status: "st-test" };
    target = () => Promise.reject(new Error("The deploy list is unavailable"));
    await renderScreen();
    expect(await screen.findByText(/The deploy list is unavailable/)).toBeTruthy();

    target = () => Promise.resolve({ url: "" });
    await renderScreen();
    expect(await screen.findByText(/Testing never uses production/)).toBeTruthy();
  });

  test("only a ticket in a testing column asks where to test", async () => {
    await renderScreen();
    await screen.findByText("Fix login");
    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/tickets/t-1/evidence"));

    expect(screen.queryByText("Where to test")).toBeNull();
    expect(api.get).not.toHaveBeenCalledWith("/api/tickets/t-1/test-target");
  });

  test("a testing ticket's target follows its newest healthy deploy live", async () => {
    currentTicket = { ...ticket, status: "st-test" };
    let commit = "abcdef1234";
    target = () => Promise.resolve({ url: "https://pr-12.example.com", kind: "preview", branch: "fix-login", deploy_id: "d-1", commit });
    const client = await renderScreen();
    expect(await screen.findByText("runs abcdef1")).toBeTruthy();
    expect(screen.getByText("https://pr-12.example.com")).toBeTruthy();
    const targetCalls = () => jest.mocked(api.get).mock.calls.filter(([url]) => url === "/api/tickets/t-1/test-target").length;

    // A running deploy sends a frame on every log flush; none of them can change the target.
    await act(async () => {
      dispatch(client)({ topic: "deploy.updated", type: "event", payload: { id: "d-2", status: "running", stack_id: "s-1" } });
    });
    expect(targetCalls()).toBe(1);

    commit = "fedcba9876";
    await act(async () => {
      dispatch(client)({ topic: "deploy.updated", type: "event", payload: { id: "d-2", status: "healthy", stack_id: "s-1" } });
    });
    expect(await screen.findByText("runs fedcba9")).toBeTruthy();
  });

  test("a save refused because the body moved shows why and keeps the body the server has", async () => {
    currentTicket = { ...ticket, body: "- [ ] Tests added" };
    jest.mocked(api.patch).mockRejectedValue(new ApiError(409, { message: "Someone saved this ticket since you opened it" }, "PATCH failed: 409"));
    await renderScreen();
    await waitFor(() => expect(screen.getByText("- [ ] Tests added").props.onTaskPress).toBeDefined());

    await act(async () => fireEvent(screen.getByText("- [ ] Tests added"), "taskPress", 0, "Tests added"));

    expect(await screen.findByText(/Someone saved this ticket since you opened it/)).toBeTruthy();
    expect(screen.getByText("- [ ] Tests added")).toBeTruthy();
  });

  test("a ticket whose project is taken away while open turns revoked, not deleted", async () => {
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
    let revoked = false;
    jest.mocked(api.get).mockImplementation(async (url: string) => {
      if (url.startsWith("/api/projects?")) return revoked ? [] : [project];
      if (url === "/api/tickets/t-1" && revoked) throw new ApiError(404, { message: "not found" }, "GET failed: 404");
      return mockGet(url);
    });
    const client = await renderScreen();
    await screen.findByText("Fix login");
    await waitFor(() => expect(client.getQueryData([getProjectsKey, "ws-1"])).toEqual([project]));

    revoked = true;
    await act(() => client.invalidateQueries());

    expect(await screen.findByText("You no longer have access to this project")).toBeTruthy();
    expect(screen.queryByText("This ticket doesn't exist or was deleted.")).toBeNull();
    expect(screen.queryByText("Fix login")).toBeNull();
  });
});
