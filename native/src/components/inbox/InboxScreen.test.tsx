import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, userEvent, waitFor, within } from "@testing-library/react-native";

import type { Href } from "expo-router";

import { api } from "@/api/client";
import { InboxScreen, subjectRoute } from "@/components/inbox/InboxScreen";
import { queryClient } from "@/lib/queryClient";
import type { Notification } from "@/models/Notification";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({
  api: { get: jest.fn(), post: jest.fn() },
}));

const mockPush = jest.fn();
let mockFocused = true;
jest.mock("expo-router", () => ({
  useRouter: () => ({ push: mockPush }),
  useNavigation: () => ({ isFocused: () => mockFocused }),
}));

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

const renderScreen = () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <InboxScreen />
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  jest.mocked(api.get).mockReset();
  jest.mocked(api.post).mockReset();
  mockPush.mockReset();
  mockFocused = true;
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

  test("each kind of notice says what happened and opens its subject", async () => {
    const opened: unknown[] = [];
    // Without a layout the list mounts its first eight rows.
    for (let i = 0; i < opens.length; i += 8) {
      const shown = opens.slice(i, i + 8);
      mockInbox(shown.map(noticeOf));
      const { unmount } = await renderScreen();
      for (const [kind, , , label] of shown) {
        mockPush.mockReset();
        const row = await screen.findByRole("button", { name: new RegExp(titleOf(kind)) });
        await act(async () => fireEvent.press(row));
        opened.push([kind, within(row).queryByText(label) && label, ...mockPush.mock.calls]);
      }
      await unmount();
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

  describe("while the run a question belongs to is looked up", () => {
    let answer: (runs: unknown[]) => void;
    beforeEach(async () => {
      mockInbox([{ ...docNotification, kind: "play.run_waiting" }, { ...docNotification, id: "n3", subject_id: "doc-2", subject_title: "Roadmap" }]);
      const serve = jest.mocked(api.get).getMockImplementation();
      const runs = new Promise((resolve) => (answer = resolve));
      jest.mocked(api.get).mockImplementation((path: string) => (path.startsWith("/api/plays/runs?") ? (runs as Promise<never>) : (serve?.(path) as Promise<never>)));
      queryClient.setQueryData(["getMe"], { user: { id: "u1" } });
      await renderScreen();
      await userEvent.setup().press(await screen.findByRole("button", { name: /Spec/ }));
      expect(mockPush).not.toHaveBeenCalled();
    });
    afterEach(() => queryClient.clear());

    test("a second tap opens one screen", async () => {
      await userEvent.setup().press(screen.getByRole("button", { name: /Spec/ }));
      await act(async () => answer([]));

      expect(mockPush.mock.calls).toEqual([["/more/docs/doc-1", { withAnchor: true }]]);
    });

    test("a tap on another notice opens that one alone", async () => {
      await userEvent.setup().press(screen.getByRole("button", { name: /Roadmap/ }));
      await act(async () => answer([]));

      expect(mockPush.mock.calls).toEqual([["/more/docs/doc-2", { withAnchor: true }]]);
    });

    test("someone who has left the inbox stays where they went", async () => {
      mockFocused = false;
      await act(async () => answer([]));

      expect(mockPush).not.toHaveBeenCalled();
    });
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

  test("mark all read marks only the selected workspace read", async () => {
    mockInbox([ticketNotification]);
    jest.mocked(api.post).mockResolvedValue(undefined);
    await renderScreen();
    await screen.findByText("Write migrations");

    await userEvent.setup().press(screen.getByRole("button", { name: "Mark all read" }));

    await waitFor(() => expect(api.post).toHaveBeenCalledWith("/api/notifications/read-all?workspace_id=ws-1"));
  });
});
