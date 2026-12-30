import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, userEvent } from "@testing-library/react-native";
import { Linking } from "react-native";

import { laneEmptyLine } from "@nexul/client-core/ticketLane";

import { api } from "@/api/client";
import { LanesSection } from "@/components/inbox/LanesSection";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));

const mockPush = jest.fn();
jest.mock("expo-router", () => ({ useRouter: () => ({ push: mockPush }) }));

const row = (id: string, number: number, title: string, extra: object) => ({
  ticket: { id, project_id: "p-1", number, title, updated_at: "2026-12-21T09:00:00Z" },
  lane: "needs_you",
  ...extra,
});

const needsYou = {
  items: [
    row("t-1", 1, "Write migrations", { reason: "question", trail_id: "run-1" }),
    row("t-2", 2, "Fix the login loop", { reason: "changes_requested", pr: { owner: "acme", repo: "app", number: 42 } }),
    { ...row("t-3", 3, "Retry the import", { reason: "claim_lapsed" }), ticket: { id: "t-3", project_id: "p-1", number: 3, title: "Retry the import", updated_at: "2026-12-21T09:00:00Z", claim: { by: "alice" } } },
  ],
  total: 3,
  counts: { needs_you: 3, working: 1, in_review: 0, ready_to_merge: 0 },
};

const working = { items: [row("t-4", 4, "Ship the release", { lane: "working", reason: "run", trail_state: "running" })], total: 1, counts: needsYou.counts };

const lanePath = (lane: string, limit = 5) => `/api/tickets/lanes?workspace_id=ws-1&lane=${lane}&limit=${limit}`;

const serve = (lanes: Record<string, unknown>) =>
  jest.mocked(api.get).mockImplementation(async (path: string) => {
    if (path === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }, { id: "ws-2", name: "Globex" }];
    if (path === "/api/projects?workspace_id=ws-1") return [{ id: "p-1", name: "Acme", prefix: "ACME" }];
    if (path in lanes) return lanes[path];
    throw new Error(`unexpected GET ${path}`);
  });

const renderSection = () =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <LanesSection />
    </QueryClientProvider>,
  );

beforeEach(() => {
  jest.mocked(api.get).mockReset();
  mockPush.mockReset();
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

describe("LanesSection", () => {
  test("a lane that fails to load says why", async () => {
    serve({});
    await renderSection();

    expect(await screen.findByText(`unexpected GET ${lanePath("needs_you")}`)).toBeTruthy();
  });

  test("a lane being read keeps the counts and shows none of the last lane's tickets", async () => {
    serve({ [lanePath("needs_you")]: needsYou, [lanePath("working")]: new Promise(() => undefined), [lanePath("in_review")]: new Promise(() => undefined) });
    await renderSection();
    await screen.findByText("Write migrations");
    const user = userEvent.setup();

    await user.press(screen.getByRole("tab", { name: /^Working/ }));
    expect(screen.queryByText("Write migrations")).toBeNull();
    expect(screen.getByLabelText("Needs you, 3")).toBeTruthy();
    expect(screen.getByLabelText("Loading your lanes")).toBeTruthy();
    expect(screen.queryByText(/more$/)).toBeNull();

    // The counts already say there is nothing here.
    await user.press(screen.getByRole("tab", { name: /^In review/ }));
    expect(screen.queryByLabelText("Loading your lanes")).toBeNull();
    expect(screen.getByText(laneEmptyLine.in_review)).toBeTruthy();
  });

  test("another workspace's lanes never stand under this one's name", async () => {
    serve({ [lanePath("needs_you")]: needsYou });
    await renderSection();
    await screen.findByText("Write migrations");
    jest.mocked(api.get).mockReturnValue(new Promise(() => undefined));

    await act(async () => useWorkspaceStore.setState({ selectedWorkspaceId: "ws-2" }));

    expect(screen.queryByText("Write migrations")).toBeNull();
  });

  test("each row says why it is in its lane and opens the ticket, a question its run, a pull request the pull request", async () => {
    serve({ [lanePath("needs_you")]: needsYou });
    const openURL = jest.spyOn(Linking, "openURL").mockResolvedValue(true);
    await renderSection();

    expect(await screen.findByLabelText("Needs you, 3")).toBeTruthy();
    expect(screen.getByLabelText("Working, 1")).toBeTruthy();
    expect(screen.getByText(/A play waits on your answer/)).toBeTruthy();
    expect(screen.getByText(/alice's claim lapsed/)).toBeTruthy();
    const user = userEvent.setup();

    await user.press(screen.getByRole("button", { name: /^Write migrations, ACME-1/ }));
    await user.press(screen.getByRole("button", { name: /^Fix the login loop, ACME-2, Changes requested on #42/ }));
    await user.press(screen.getByRole("link", { name: "Open acme/app#42" }));

    expect(mockPush.mock.calls).toEqual([
      ["/board/run/run-1", { withAnchor: true }],
      ["/board/ticket/t-2", { withAnchor: true }],
    ]);
    expect(openURL).toHaveBeenCalledWith("https://github.com/acme/app/pull/42");
  });

  test("picking another lane reads that lane alone, with every lane's count", async () => {
    serve({ [lanePath("needs_you")]: needsYou, [lanePath("working")]: working });
    await renderSection();
    await screen.findByLabelText("Working, 1");
    const before = jest.mocked(api.get).mock.calls.length;

    await userEvent.setup().press(screen.getByLabelText("Working, 1"));

    expect(await screen.findByText(/A play is running/)).toBeTruthy();
    expect(jest.mocked(api.get).mock.calls.slice(before).map(([path]) => path)).toEqual([lanePath("working")]);
  });
});
