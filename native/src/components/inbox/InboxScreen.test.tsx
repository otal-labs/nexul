import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, userEvent, waitFor, within } from "@testing-library/react-native";

import type { Href } from "expo-router";

import { State, type PanGesture } from "react-native-gesture-handler";
import { fireGestureHandler, getByGestureTestId } from "react-native-gesture-handler/jest-utils";

import { api } from "@/api/client";
import { InboxScreen, subjectRoute } from "@/components/inbox/InboxScreen";
import { dispatch } from "@/hooks/useLiveEvents";
import type { Notification } from "@/models/Notification";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({
  api: { get: jest.fn(), post: jest.fn() },
}));

const mockPush = jest.fn();
const mockRouter = { push: mockPush };
let mockFocused = true;
const mockNavigation = { isFocused: () => mockFocused };
jest.mock("expo-router", () => ({
  useRouter: () => mockRouter,
  useNavigation: () => mockNavigation,
}));

// Every row draws one disc each time it renders.
const mockDiscs = { drawn: 0 };
jest.mock("@/components/Disc", () => {
  const { Disc } = jest.requireActual<typeof import("@/components/Disc")>("@/components/Disc");
  return {
    Disc: (props: React.ComponentProps<typeof Disc>) => {
      mockDiscs.drawn += 1;
      return <Disc {...props} />;
    },
  };
});

const ticketNotification = {
  id: "n1",
  user_id: "u1",
  workspace_id: "ws-1",
  kind: "ticket.assigned",
  subject_type: "ticket",
  subject_id: "t-1",
  subject_title: "Write migrations",
  read: false,
  created_at: "2026-08-12T12:00:00Z",
};

const docNotification = {
  id: "n2",
  user_id: "u1",
  workspace_id: "ws-1",
  kind: "doc.updated",
  subject_type: "doc",
  subject_id: "doc-1",
  subject_title: "Spec",
  read: true,
  created_at: "2026-08-02T11:00:00Z",
};

// A notice's kind, subject and label, where it opens, and whether that is under the Board.
const opens: [kind: string, subjectType: string, subjectId: string, label: string, route: Href, board?: boolean][] = [
  ["doc.questions_asked", "doc", "doc-1", "New questions", "/more/docs/doc-1?view=questions"],
  ["doc.questions_answered", "doc", "doc-1", "Questions answered", "/more/docs/doc-1?view=questions"],
  ["doc.change_proposed", "doc", "doc-1", "Change requested", "/more/docs/doc-1?view=changes"],
  ["doc.change_decided", "doc", "doc-1", "Change decided", "/more/docs/doc-1"],
  ["service.container_stopped", "stack", "stack-1", "Service crashed", "/deploys/stack/stack-1"],
  ["machine.threshold_crossed", "machine", "mc-1", "Disk over the limit", "/more/runners/machine/mc-1"],
  ["instance.backup_failed", "backups", "nexul-20261219.db", "Backup failed", { pathname: "/more/backups", params: { notice: "n-instance.backup_failed" } }],
  ["notification.destination_switched_off", "destination", "nd-1", "Destination switched off", { pathname: "/more/destinations/[id]", params: { id: "nd-1", workspace: "ws-1" } }],
  ["shipped.digest", "shipped", "p-1", "Weekly digest", "/inbox/shipped/n-shipped.digest"],
  ["stack.on_call_handover", "on_call_week", "p-1:2026-12-28", "On call", "/inbox/on-call/p-1"],
  ["stack.on_call_assigned", "on_call", "p-1", "On call", "/inbox/on-call/p-1"],
  ["meeting.invited", "meeting", "m-1", "Invited to a meeting", "/more/calendar/m-1"],
  ["memory.proposed", "memory_proposals", "p-1", "Memory proposed", "/inbox/proposals/p-1"],
  ["approval.requested", "approval", "tok-1", "Needs your approval", "/inbox/approvals/tok-1"],
  ["auto_play.cap_crossed", "run_caps", "ws-1", "Run cap", "/inbox/run-caps/n-auto_play.cap_crossed"],
  ["chat.agent_asked", "conversation", "c-1", "Agent question", "/chat/c-1"],
  ["ticket.due_soon", "ticket", "t-1", "Due soon", "/board/ticket/t-1", true],
  ["secret_scan.found", "secret_findings", "p-1", "Secret pushed", { pathname: "/board/repos/[projectId]", params: { projectId: "p-1", notice: "n-secret_scan.found" } }, true],
  ["mail.dropped", "mail_address", "p-1", "Mail dropped", { pathname: "/board/project/[id]", params: { id: "p-1" } }, true],
  ["doc.mirror.push_failed", "docs_mirror", "p-1", "Docs push failed", { pathname: "/board/project/[id]", params: { id: "p-1" } }, true],
];
const titleOf = (kind: string) => `About ${kind}`;
const noticeOf = ([kind, subject_type, subject_id]: (typeof opens)[number]) =>
  ({ ...docNotification, id: `n-${kind}`, kind, subject_type, subject_id, subject_title: titleOf(kind) }) as Notification;

// Serves the selected workspace's inbox; any other path is a request the screen should not make.
const mockInbox = (notifications: unknown[], permissions: string[] = ["tickets:read"]) =>
  jest.mocked(api.get).mockImplementation((path: string) => {
    if (path === "/api/workspaces") return Promise.resolve([{ id: "ws-1", name: "Acme" }]);
    if (path === "/api/workspaces/ws-1/me") return Promise.resolve({ role_name: "Member", permissions });
    if (path === "/api/notifications?workspace_id=ws-1") return Promise.resolve(notifications);
    if (path.startsWith("/api/tickets/lanes?workspace_id=ws-1&")) return Promise.resolve({ items: [], total: 0, counts: { needs_you: 0, working: 0, in_review: 0, ready_to_merge: 0 } });
    if (path === "/api/projects?workspace_id=ws-1") return Promise.resolve([]);
    return Promise.reject(new Error(`unexpected GET ${path}`));
  });

const renderScreen = async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await render(
    <QueryClientProvider client={client}>
      <InboxScreen />
    </QueryClientProvider>,
  );
  return client;
};

beforeEach(() => {
  jest.mocked(api.get).mockReset();
  jest.mocked(api.post).mockReset();
  mockPush.mockReset();
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

describe("InboxScreen", () => {
  test("renders notifications newest first, tap marks read and opens the subject", async () => {
    mockInbox([ticketNotification, docNotification]);
    jest.mocked(api.post).mockResolvedValue(undefined);
    await renderScreen();

    const titles = await screen.findAllByText(/Write migrations|Spec/);
    expect(titles.map((node) => node.props.children)).toEqual(["Write migrations", "Spec"]);
    expect(screen.getByLabelText("Unread")).toBeTruthy();

    await userEvent.setup().press(screen.getByRole("button", { name: /Write migrations/ }));

    expect(api.post).toHaveBeenCalledWith("/api/notifications/n1/read");
    expect(mockPush).toHaveBeenCalledWith("/board/ticket/t-1", { withAnchor: true });
  });

  test.each([
    ["an unread row", /Write migrations/, "Mark read", "markRead", "/api/notifications/n1/read"],
    ["a read row", /Spec/, "Mark unread", "markUnread", "/api/notifications/n2/unread"],
  ])("%s offers one flip, the swipe's alternative, and makes it without opening the row", async (_name, title, label, actionName, path) => {
    mockInbox([ticketNotification, docNotification]);
    jest.mocked(api.post).mockResolvedValue(undefined);
    await renderScreen();
    const row = await screen.findByRole("button", { name: title });

    expect(row.props.accessibilityActions).toEqual([{ name: actionName, label }]);
    await act(() => fireEvent(row, "accessibilityAction", { nativeEvent: { actionName } }));

    expect(api.post).toHaveBeenCalledWith(path);
    expect(mockPush).not.toHaveBeenCalled();
  });

  test("a second tap, landing before the first one's screen covers the list, opens nothing more", async () => {
    mockInbox([docNotification]);
    await renderScreen();
    const row = await screen.findByRole("button", { name: /Spec/ });

    await act(async () => fireEvent.press(row));
    mockFocused = false;
    await act(async () => fireEvent.press(row));
    mockFocused = true;

    expect(mockPush).toHaveBeenCalledTimes(1);
  });

  test("tapping an already-read row opens its subject without marking read again", async () => {
    mockInbox([ticketNotification, docNotification]);
    await renderScreen();
    await screen.findByText("Spec");

    await userEvent.setup().press(screen.getByRole("button", { name: /Spec/ }));

    expect(api.post).not.toHaveBeenCalled();
    expect(mockPush).toHaveBeenCalledWith("/more/docs/doc-1", { withAnchor: true });
  });

  test("each kind of notice says what happened and opens its subject", async () => {
    const opened: unknown[] = [];
    // One at a time: two notices about one subject are one row.
    for (const shown of opens.map((open) => [open])) {
      mockInbox(shown.map(noticeOf));
      await renderScreen();
      for (const [kind, , , label] of shown) {
        mockPush.mockReset();
        const row = await screen.findByRole("button", { name: new RegExp(titleOf(kind)) });
        await act(async () => fireEvent.press(row));
        opened.push([kind, within(row).queryByText(label) && label, ...mockPush.mock.calls]);
      }
      await screen.unmount();
    }

    expect(opened).toEqual(opens.map(([kind, , , label, route]) => [kind, label, [route, { withAnchor: true }]]));
  });

  test("without the Board, only what opens under it opens nothing", () => {
    expect(opens.map((row) => [row[0], subjectRoute(noticeOf(row), false)])).toEqual(opens.map(([kind, , , , route, board]) => [kind, board ? null : route]));
  });

  test.each([
    ["memory", "mem-1", "/more/memories/mem-1"],
    ["automation", "au-1", "/more/automations/au-1"],
    ["access_review", "access_review", "/more/access-review"],
  ])("a notice about a %s opens its screen", (subject_type, subject_id, route) => {
    expect(subjectRoute({ ...docNotification, subject_type, subject_id } as Notification, false)).toBe(route);
  });

  test("tapping a ticket notification marks it read but stays in the inbox without tickets:read", async () => {
    mockInbox([ticketNotification], []);
    jest.mocked(api.post).mockResolvedValue(undefined);
    await renderScreen();
    await screen.findByText("Write migrations");
    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/workspaces/ws-1/me"));

    await userEvent.setup().press(screen.getByRole("button", { name: /Write migrations/ }));

    expect(api.post).toHaveBeenCalledWith("/api/notifications/n1/read");
    expect(mockPush).not.toHaveBeenCalled();
  });

  // Neither tap waits for the server: the question's run is found by its own screen, and the ticket's text is asked for first.
  test("a question's notice opens its run with no read, and a ticket's asks for the ticket before anything else", async () => {
    mockInbox([{ ...ticketNotification, kind: "play.run_waiting", subject_title: "Triage" }, { ...ticketNotification, id: "n3", subject_id: "t-3", subject_title: "Fix login" }]);
    jest.mocked(api.post).mockReturnValue(new Promise(() => undefined));
    await renderScreen();
    const question = await screen.findByText(/Triage/);
    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/projects?workspace_id=ws-1"));
    jest.mocked(api.get).mockClear();

    await fireEvent.press(question);
    expect(mockPush).toHaveBeenLastCalledWith({ pathname: "/board/run/[id]", params: { id: "waiting", type: "ticket", target: "t-1" } }, { withAnchor: true });
    expect(api.get).not.toHaveBeenCalled();

    await fireEvent.press(screen.getByText(/Fix login/));
    expect(mockPush).toHaveBeenLastCalledWith("/board/ticket/t-3", { withAnchor: true });
    expect(jest.mocked(api.get).mock.calls[0]).toEqual(["/api/tickets/t-3"]);
  });

  test("a new notice renders its own row and no other", async () => {
    const subjects = ["Fix login", "Add board", "Ship it", "Write docs"].map((title, i) => ({ ...docNotification, id: `d${i}`, subject_id: `doc-${i}`, subject_title: title }));
    mockInbox(subjects);
    const client = await renderScreen();
    await screen.findByText("Write docs");
    mockInbox([{ ...docNotification, id: "d9", subject_id: "doc-9", subject_title: "Brand new" }, ...subjects]);
    mockDiscs.drawn = 0;

    await act(async () => dispatch(client)({ topic: "notification.created", type: "event", payload: {} }));

    expect(await screen.findByText("Brand new")).toBeTruthy();
    expect(mockDiscs.drawn).toBe(1);
  });

  // The list holds one gesture for every row, so it has to find the row the finger landed on.
  test("a row pulled aside is marked read, one let go early isn't, and a pull on a section's head does nothing", async () => {
    mockInbox([ticketNotification, { ...ticketNotification, id: "n4", subject_id: "t-4", subject_title: "Add board" }]);
    jest.mocked(api.post).mockResolvedValue(undefined);
    await renderScreen();
    const row = await screen.findByRole("button", { name: /Add board/ });
    const pull = async (from: Parameters<typeof fireEvent>[0], translationX: number) => {
      await fireEvent(screen.getByTestId("inbox-list"), "startShouldSetResponderCapture");
      await fireEvent(from, "pressIn");
      await act(async () =>
        fireGestureHandler<PanGesture>(getByGestureTestId("inbox-swipe"), [{ state: State.BEGAN }, { state: State.ACTIVE }, { translationX }, { state: State.END, translationX, velocityX: 0 }]),
      );
    };

    await pull(row, -30);
    expect(api.post).not.toHaveBeenCalled();
    await pull(screen.getByTestId("inbox-list"), -120);
    expect(api.post).not.toHaveBeenCalled();
    await pull(screen.getByRole("button", { name: /Write migrations/ }), -120);
    expect(jest.mocked(api.post).mock.calls).toEqual([["/api/notifications/n1/read"]]);
  });

  test("mark all read marks only the selected workspace read", async () => {
    mockInbox([ticketNotification]);
    jest.mocked(api.post).mockResolvedValue(undefined);
    await renderScreen();
    await screen.findByText("Write migrations");

    await userEvent.setup().press(screen.getByRole("button", { name: "Mark all read" }));

    await waitFor(() => expect(api.post).toHaveBeenCalledWith("/api/notifications/read-all?workspace_id=ws-1"));
  });
});
