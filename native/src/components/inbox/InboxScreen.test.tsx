import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, userEvent, waitFor } from "@testing-library/react-native";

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
jest.mock("expo-router", () => ({
  useRouter: () => mockRouter,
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

  test("tapping an already-read row opens its subject without marking read again", async () => {
    mockInbox([ticketNotification, docNotification]);
    await renderScreen();
    await screen.findByText("Spec");

    await userEvent.setup().press(screen.getByRole("button", { name: /Spec/ }));

    expect(api.post).not.toHaveBeenCalled();
    expect(mockPush).toHaveBeenCalledWith("/more/docs/doc-1", { withAnchor: true });
  });

  test.each(["doc.questions_asked", "doc.questions_answered"])("tapping a %s notice opens the doc on its questions", async (kind) => {
    mockInbox([{ ...docNotification, kind }]);
    await renderScreen();
    await screen.findByText("Spec");

    await userEvent.setup().press(screen.getByRole("button", { name: /Spec/ }));

    expect(mockPush).toHaveBeenCalledWith("/more/docs/doc-1?view=questions", { withAnchor: true });
  });

  test("tapping a change-request notice opens the doc on its changes, and a decided one on the doc", async () => {
    mockInbox([
      { ...docNotification, id: "n-a", kind: "doc.change_proposed", subject_title: "Change requested on Spec" },
      { ...docNotification, id: "n-b", kind: "doc.change_decided", subject_id: "doc-2", subject_title: "Change accepted on Spec" },
    ]);
    await renderScreen();
    await screen.findByText("Change requested on Spec");

    await userEvent.setup().press(screen.getByRole("button", { name: /Change requested on Spec/ }));
    await userEvent.setup().press(screen.getByRole("button", { name: /Change accepted on Spec/ }));

    expect(mockPush.mock.calls).toEqual([
      ["/more/docs/doc-1?view=changes", { withAnchor: true }],
      ["/more/docs/doc-2", { withAnchor: true }],
    ]);
  });

  test("tapping a crashed-service notice opens the stack's screen", async () => {
    mockInbox([{ ...docNotification, kind: "service.container_stopped", subject_type: "stack", subject_id: "stack-1", subject_title: "api crashed on web: exit 1" }]);
    await renderScreen();
    await screen.findByText("api crashed on web: exit 1");

    await userEvent.setup().press(screen.getByRole("button", { name: /api crashed/ }));

    expect(screen.getByText("Service crashed")).toBeTruthy();
    expect(mockPush).toHaveBeenCalledWith("/deploys/stack/stack-1", { withAnchor: true });
  });

  test("tapping an error-rate notice opens the stack's screen", async () => {
    mockInbox([{ ...docNotification, kind: "stack.error_rate_crossed", subject_type: "stack", subject_id: "stack-1", subject_title: "5xx at 12% on web over the last 5 minutes, above 5%" }]);
    await renderScreen();
    await screen.findByText(/5xx at 12% on web/);

    await userEvent.setup().press(screen.getByRole("button", { name: /5xx at 12%/ }));

    expect(screen.getByText("5xx over the limit")).toBeTruthy();
    expect(mockPush).toHaveBeenCalledWith("/deploys/stack/stack-1", { withAnchor: true });
  });

  test("tapping a disk notice opens the machine's disk and memory", async () => {
    mockInbox([{ ...docNotification, kind: "machine.threshold_crossed", subject_type: "machine", subject_id: "mc-1", subject_title: "Disk on acme-box over 85% for 10 minutes" }]);
    await renderScreen();
    await screen.findByText(/Disk on acme-box/);

    await userEvent.setup().press(screen.getByRole("button", { name: /Disk on acme-box/ }));

    expect(screen.getByText("Disk over the limit")).toBeTruthy();
    expect(mockPush).toHaveBeenCalledWith("/more/runners/machine/mc-1", { withAnchor: true });
  });

  test("tapping a backup notice opens the instance's backups with its title", async () => {
    mockInbox([{ ...docNotification, kind: "instance.backup_failed", subject_type: "backups", subject_id: "nexul-20261219.db", subject_title: "Tonight's backup failed: the bucket refused the upload" }], []);
    await renderScreen();
    await screen.findByText(/the bucket refused the upload/);

    await userEvent.setup().press(screen.getByRole("button", { name: /the bucket refused the upload/ }));

    expect(screen.getByText("Backup failed")).toBeTruthy();
    expect(mockPush).toHaveBeenCalledWith(
      { pathname: "/more/backups", params: { notice: docNotification.id } },
      { withAnchor: true },
    );
  });

  test("tapping a switched-off destination's notice opens that destination", async () => {
    mockInbox([{ ...docNotification, kind: "notification.destination_switched_off", subject_type: "destination", subject_id: "nd-1", subject_title: "#ops was switched off" }], []);
    await renderScreen();
    await screen.findByText(/#ops was switched off/);

    await userEvent.setup().press(screen.getByRole("button", { name: /#ops was switched off/ }));

    expect(mockPush).toHaveBeenCalledWith(
      { pathname: "/more/destinations/[id]", params: { id: "nd-1", workspace: docNotification.workspace_id } },
      { withAnchor: true },
    );
  });

  test("tapping a weekly digest opens its week, not nowhere", async () => {
    mockInbox([{ ...docNotification, kind: "shipped.digest", subject_type: "shipped", subject_id: "p-1", subject_title: "3 tickets shipped in Acme Shop" }], []);
    await renderScreen();
    await screen.findByText(/3 tickets shipped/);

    await userEvent.setup().press(screen.getByRole("button", { name: /3 tickets shipped/ }));

    expect(screen.getByText("Weekly digest")).toBeTruthy();
    expect(mockPush).toHaveBeenCalledWith(`/inbox/shipped/${docNotification.id}`, { withAnchor: true });
  });

  test("tapping a secrets notice opens the project's repositories with its title, and nothing for a viewer without the Board", async () => {
    const notice = { ...docNotification, kind: "secret_scan.found", subject_type: "secret_findings", subject_id: "p-1", subject_title: "A push to acme/api added 2 possible secret(s); its findings list where." };
    mockInbox([notice]);
    await renderScreen();
    await screen.findByText(/A push to acme\/api/);

    await userEvent.setup().press(screen.getByRole("button", { name: /A push to acme\/api/ }));

    expect(screen.getByText("Secret pushed")).toBeTruthy();
    expect(mockPush).toHaveBeenCalledWith({ pathname: "/board/repos/[projectId]", params: { projectId: "p-1", notice: notice.id } }, { withAnchor: true });
    expect(subjectRoute(notice as Notification, false)).toBeNull();
  });

  test.each([
    ["mail.dropped", "mail_address", "Mail dropped"],
    ["doc.mirror.push_failed", "docs_mirror", "Docs push failed"],
  ])("a %s notice says what happened and opens the project's settings, and nothing for a viewer without the Board", async (kind, subject, label) => {
    const notice = { ...docNotification, kind, subject_type: subject, subject_id: "p-1", subject_title: "Acme Shop needs a look" };
    mockInbox([notice]);
    await renderScreen();
    await screen.findByText("Acme Shop needs a look");

    await userEvent.setup().press(screen.getByRole("button", { name: /Acme Shop needs a look/ }));

    expect(screen.getByText(label)).toBeTruthy();
    expect(mockPush).toHaveBeenCalledWith({ pathname: "/board/project/[id]", params: { id: "p-1" } }, { withAnchor: true });
    expect(subjectRoute(notice as Notification, false)).toBeNull();
  });

  test.each([
    ["stack.on_call_handover", "on_call_week", "p-1:2026-12-28"],
    ["stack.on_call_assigned", "on_call", "p-1"],
  ])("tapping a %s notice opens the project's weeks", async (kind, subject, id) => {
    mockInbox([{ ...docNotification, kind, subject_type: subject, subject_id: id, subject_title: "Alice asks you to take an on-call week" }], []);
    await renderScreen();
    await screen.findByText(/Alice asks you/);

    await userEvent.setup().press(screen.getByRole("button", { name: /Alice asks you/ }));

    expect(mockPush).toHaveBeenCalledWith("/inbox/on-call/p-1", { withAnchor: true });
  });

  test("tapping a meeting notice opens the meeting, whatever the viewer's role", async () => {
    mockInbox([{ ...docNotification, kind: "meeting.invited", subject_type: "meeting", subject_id: "m-1", subject_title: "Sprint planning" }], []);
    await renderScreen();
    await screen.findByText("Sprint planning");

    await userEvent.setup().press(screen.getByRole("button", { name: /Sprint planning/ }));

    expect(screen.getByText("Invited to a meeting")).toBeTruthy();
    expect(mockPush).toHaveBeenCalledWith("/more/calendar/m-1", { withAnchor: true });
  });

  test("tapping a memory-proposed notice opens the project's open proposals", async () => {
    mockInbox([{ ...docNotification, kind: "memory.proposed", subject_type: "memory_proposals", subject_id: "p-1", subject_title: "Restart the worker twice" }], []);
    await renderScreen();
    await screen.findByText("Restart the worker twice");

    await userEvent.setup().press(screen.getByRole("button", { name: /Restart the worker twice/ }));

    expect(screen.getByText("Memory proposed")).toBeTruthy();
    expect(mockPush).toHaveBeenCalledWith("/inbox/proposals/p-1", { withAnchor: true });
  });

  test.each([
    ["memory", "mem-1", "/more/memories/mem-1"],
    ["automation", "au-1", "/more/automations/au-1"],
    ["access_review", "access_review", "/more/access-review"],
  ])("a notice about a %s opens its screen", (subject_type, subject_id, route) => {
    expect(subjectRoute({ ...docNotification, subject_type, subject_id } as Notification, false)).toBe(route);
  });

  test("tapping an approval notice opens the token's calls", async () => {
    mockInbox([{ ...docNotification, kind: "approval.requested", subject_type: "approval", subject_id: "tok-1", subject_title: "Acme deploy bot asks to run stack_deploy." }], []);
    await renderScreen();
    await screen.findByText("Acme deploy bot asks to run stack_deploy.");

    await userEvent.setup().press(screen.getByRole("button", { name: /Acme deploy bot asks to run/ }));

    expect(screen.getByText("Needs your approval")).toBeTruthy();
    expect(mockPush).toHaveBeenCalledWith("/inbox/approvals/tok-1", { withAnchor: true });
  });

  test("tapping a run cap notice opens it by its own id, where the line says the cap is lifted on the web", async () => {
    mockInbox([{ ...docNotification, id: "n-cap", kind: "auto_play.cap_crossed", subject_type: "run_caps", subject_id: "ws-1", subject_title: "Automatic runs this month: 80 of 100, 80% of the cap" }], []);
    await renderScreen();
    await screen.findByText("Automatic runs this month: 80 of 100, 80% of the cap");

    await userEvent.setup().press(screen.getByRole("button", { name: /Automatic runs this month/ }));

    expect(screen.getByText("Run cap")).toBeTruthy();
    expect(mockPush).toHaveBeenCalledWith("/inbox/run-caps/n-cap", { withAnchor: true });
  });

  test("tapping an agent-question notice opens its conversation", async () => {
    mockInbox([{ ...docNotification, kind: "chat.agent_asked", subject_type: "conversation", subject_id: "c-1", subject_title: "Which branch holds the fix?" }], []);
    await renderScreen();
    await screen.findByText("Which branch holds the fix?");

    await userEvent.setup().press(screen.getByRole("button", { name: /Which branch holds the fix/ }));

    expect(screen.getByText("Agent question")).toBeTruthy();
    expect(mockPush).toHaveBeenCalledWith("/chat/c-1", { withAnchor: true });
  });

  test("tapping a due-soon notice opens the ticket", async () => {
    mockInbox([{ ...ticketNotification, kind: "ticket.due_soon", subject_title: "Write migrations is due tomorrow" }]);
    await renderScreen();
    await screen.findByText("Write migrations is due tomorrow");

    await userEvent.setup().press(screen.getByRole("button", { name: /due tomorrow/ }));

    expect(screen.getByText("Due soon")).toBeTruthy();
    expect(mockPush).toHaveBeenCalledWith("/board/ticket/t-1", { withAnchor: true });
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
