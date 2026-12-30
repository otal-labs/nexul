import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, userEvent, waitFor } from "@testing-library/react-native";

import type { ErrorGroup, ErrorTracking } from "@nexul/client-core/errorGroups";
import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";

import { api } from "@/api/client";
import { StackErrors } from "@/components/deploys/StackErrors";
import { dispatch } from "@/hooks/useLiveEvents";
import { getMyRoleKey } from "@/hooks/WorkspaceHooks";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), patch: jest.fn() } }));

const mockPush = jest.fn();
jest.mock("expo-router", () => ({ useRouter: () => ({ push: mockPush }) }));
const mockDenied = new Set<string>();
jest.mock("@/hooks/WorkspaceHooks", () => ({
  ...jest.requireActual<object>("@/hooks/WorkspaceHooks"),
  useAreaAccess: () => (area: string) => !mockDenied.has(area),
}));

const group: ErrorGroup = {
  id: "g-1",
  stack_id: "s-1",
  title: "ValueError: bad cart total",
  culprit: "shop/cart.py in total",
  level: "error",
  status: "open",
  count: 1204,
  first_seen: "2026-12-20T09:00:00Z",
  last_seen: new Date(Date.now() - 5 * 60_000).toISOString(),
  ticket_id: "t-1",
  latest: {},
};

let me: MyWorkspaceInfo;
let current: ErrorTracking;
let archived: ErrorTracking;
let client: QueryClient;

// The moves wait on the viewer's role, read after the workspace list, so the rows can render first.
const roleLoaded = () => waitFor(() => expect(client.getQueryData([getMyRoleKey, "ws-1"])).toBeDefined());

const errorReads = () => jest.mocked(api.get).mock.calls.filter(([url]) => url.startsWith("/api/stacks/s-1/errors")).length;

const renderErrors = () => {
  jest.mocked(api.get).mockImplementation((url: string) => {
    if (url === "/api/workspaces") return Promise.resolve([{ id: "ws-1", name: "Acme" }]);
    if (url === "/api/workspaces/ws-1/me") return Promise.resolve(me);
    if (url === "/api/stacks/s-1/errors?archived=true") return Promise.resolve(archived);
    if (url === "/api/stacks/s-1/errors") return Promise.resolve(current);
    return Promise.reject(new Error(`unexpected ${url}`));
  });
  client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <StackErrors stackId="s-1" projectId="p-1" answer={undefined} />
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  mockDenied.clear();
  mockPush.mockReset();
  jest.mocked(api.patch).mockReset();
  me = { role_name: "Developer", permissions: ["stacks:logs", "stacks:write", "tickets:read"], show_locked_actions: false };
  current = { stack_id: "s-1", dsn: "https://key@example.com/1", groups: [group], total: 1 };
  archived = { stack_id: "s-1", dsn: "https://key@example.com/1", groups: [], total: 0 };
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

describe("StackErrors", () => {
  test("a refused status change says why on the row and leaves the group open", async () => {
    jest.mocked(api.patch).mockRejectedValue(new Error("You can't change this stack's errors."));
    await renderErrors();

    await userEvent.press(await screen.findByRole("button", { name: `Resolve ${group.title}` }));

    expect(await screen.findByText("You can't change this stack's errors.")).toBeTruthy();
    expect(screen.getByRole("button", { name: `Resolve ${group.title}` })).toBeTruthy();
  });

  test("a viewer whose roles can't change stacks sees the groups with no moves", async () => {
    me = { role_name: "Client", permissions: ["stacks:logs"], show_locked_actions: false };
    await renderErrors();

    expect(await screen.findByText(group.title)).toBeTruthy();
    await roleLoaded();
    expect(screen.queryByRole("button", { name: `Resolve ${group.title}` })).toBeNull();
    expect(screen.queryByRole("button", { name: `Archive ${group.title}` })).toBeNull();
  });

  test("a group shows its count and last seen, and resolves", async () => {
    jest.mocked(api.patch).mockResolvedValue({ ...group, status: "resolved" });
    await renderErrors();

    expect(await screen.findByText(/^1,204× · last seen \d+m$/)).toBeTruthy();
    await userEvent.press(await screen.findByRole("button", { name: `Resolve ${group.title}` }));

    expect(api.patch).toHaveBeenCalledWith("/api/error-groups/g-1", { status: "resolved" });
  });

  test("a move shows on the tap, before the server answers", async () => {
    jest.mocked(api.patch).mockReturnValue(new Promise(() => undefined));
    await renderErrors();

    await userEvent.press(await screen.findByRole("button", { name: `Resolve ${group.title}` }));

    expect(await screen.findByRole("button", { name: `Reopen ${group.title}` })).toBeTruthy();
  });

  test("an archived group reopens from the Archived view", async () => {
    archived = { ...archived, groups: [{ ...group, status: "archived" }], total: 1 };
    jest.mocked(api.patch).mockResolvedValue(group);
    await renderErrors();

    await userEvent.press(await screen.findByRole("tab", { name: "Archived" }));
    await userEvent.press(await screen.findByRole("button", { name: `Reopen ${group.title}` }));

    expect(api.patch).toHaveBeenCalledWith("/api/error-groups/g-1", { status: "open" });
  });

  test("the Archived view never shows the open groups while it is read", async () => {
    await renderErrors();
    await screen.findByText(group.title);
    jest.mocked(api.get).mockReturnValue(new Promise(() => undefined));

    await userEvent.press(screen.getByRole("tab", { name: "Archived" }));

    expect(screen.queryByText(group.title)).toBeNull();
  });

  test("a group's ticket opens from its row", async () => {
    await renderErrors();

    await userEvent.press(await screen.findByRole("button", { name: `Ticket of ${group.title}` }));

    expect(mockPush).toHaveBeenCalledWith("/board/ticket/t-1", { withAnchor: true });
  });

  test("a viewer who can't read tickets gets no Ticket button", async () => {
    mockDenied.add("tickets");
    await renderErrors();

    expect(await screen.findByText(group.title)).toBeTruthy();
    expect(screen.queryByRole("button", { name: `Ticket of ${group.title}` })).toBeNull();
  });

  test("a regressed group names the commit it came back under, and a regression frame shows it", async () => {
    current = { ...current, groups: [{ ...group, first_deploy: { id: "dep-1", commit: "a1b2c3d4e5f6" } }] };
    await renderErrors();
    expect(await screen.findByText(/· since a1b2c3d$/)).toBeTruthy();
    expect(screen.queryByText(/regressed in/)).toBeNull();

    current = { ...current, groups: [{ ...group, first_deploy: { id: "dep-1", commit: "a1b2c3d4e5f6" }, regressed_in: { id: "dep-2", commit: "f00dbabe1234" } }] };
    const frame = { group_id: "g-1", stack_id: "s-1", project_id: "p-1", title: group.title, status: "open", count: 2, deploy_id: "dep-2", commit: "f00dbabe1234" } as const;
    await act(async () => dispatch(client)({ topic: "error.regressed", type: "event", payload: frame }));

    expect(await screen.findByText(" · regressed in f00dbab")).toBeTruthy();
  });

  test("an error frame rereads only the stack it names", async () => {
    current = { ...current, groups: [], total: 0 };
    await renderErrors();
    expect(await screen.findByText("No errors yet.")).toBeTruthy();
    const before = errorReads();
    current = { ...current, groups: [group], total: 1 };
    const frame = { group_id: "g-1", project_id: "p-1", title: group.title, status: "open", count: 1 } as const;

    await act(async () => dispatch(client)({ topic: "error.group_created", type: "event", payload: { ...frame, stack_id: "s-2" } }));
    expect(errorReads()).toBe(before);

    await act(async () => dispatch(client)({ topic: "error.group_created", type: "event", payload: { ...frame, stack_id: "s-1" } }));
    expect(await screen.findByText(group.title)).toBeTruthy();
  });
});
