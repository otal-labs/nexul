import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, userEvent, waitFor } from "@testing-library/react-native";

import type { DryRun } from "@nexul/client-core/dryRun";
import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { AutoPlayRow } from "@/components/plays/AutoPlayRow";
import type { AutoPlay } from "@/models/Play";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn(), patch: jest.fn() } }));

const mockPush = jest.fn();
jest.mock("expo-router", () => ({ router: { push: (...args: unknown[]) => mockPush(...args) } }));

const autoPlay: AutoPlay = {
  id: "ap-1",
  play_id: "pl-1",
  workspace_id: "ws-1",
  enabled: false,
  moment: "ticket.created",
  moment_stage: null,
  schedule: null,
  one_at_a_time: false,
  resource: "",
  conditions: { match: "all", groups: [] },
  priority: { rules: [], otherwise: "normal" },
  once_within_minutes: 0,
  run_on: "developer",
  run_as: "",
  computer_rule: {},
  computer_ids: [],
  computer_id: "",
  memory_ids: [],
  created_by: "u-1",
  created_at: "2026-12-01T00:00:00Z",
  updated_at: "2026-12-01T00:00:00Z",
};

const line = (over: Partial<DryRun["lines"][number]>): DryRun["lines"][number] => ({
  ticket_id: "t-1",
  key: "ACME-1",
  title: "Fix the login",
  in: true,
  why: "",
  waiting_on: null,
  outcome: "start",
  person_id: "u-1",
  person: "alice",
  priority: "normal",
  computer_id: "c-1",
  computer: "Studio Mac",
  toolset: "full",
  asks_before: null,
  prompt: "",
  ...over,
});

let me: MyWorkspaceInfo;

const client = () => new QueryClient({ defaultOptions: { queries: { retry: false } } });

const row = (queryClient: QueryClient, subject: "ticket" | "doc", shown: AutoPlay = autoPlay) => (
  <QueryClientProvider client={queryClient}>
    <AutoPlayRow autoPlay={shown} subject={subject} first />
  </QueryClientProvider>
);

const renderRow = (subject: "ticket" | "doc") => render(row(client(), subject));

const answer: DryRun = { auto_play_id: "ap-1", checked: 3, matched: 1, unchecked: false, lines: [] };

beforeEach(() => {
  me = { role_name: "Developer", permissions: ["autoplays:read", "autoplays:write"], show_locked_actions: false };
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  mockPush.mockReset();
  jest.mocked(api.post).mockReset();
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/me") return me;
    if (url === "/api/workspaces/ws-1/people") return { users: [], agents: [] };
    if (url.startsWith("/api/projects?")) return [];
    throw new Error(`unexpected GET ${url}`);
  });
});

describe("AutoPlayRow's Test", () => {
  test("a test the server refuses shows why and lists nothing", async () => {
    jest.mocked(api.post).mockRejectedValue(new ApiError(400, { message: "Pick whose computers it runs on first.", code: "invalid" }, "POST failed: 400"));
    await renderRow("ticket");

    await userEvent.setup().press(await screen.findByRole("button", { name: "Test When a ticket is created" }));

    expect(await screen.findByText("Pick whose computers it runs on first.")).toBeTruthy();
    expect(screen.queryByText(/Would take/)).toBeNull();
  });

  test("a viewer whose role can't change auto plays gets no Test", async () => {
    me = { role_name: "Client", permissions: ["autoplays:read"], show_locked_actions: false };
    await renderRow("ticket");

    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/workspaces/ws-1/me"));
    expect(screen.queryByRole("button", { name: /^Test/ })).toBeNull();
  });

  test("a doc play's auto play offers no Test, since a dry run lists tickets", async () => {
    await renderRow("doc");

    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/workspaces/ws-1/me"));
    expect(screen.queryByRole("button", { name: /^Test/ })).toBeNull();
  });

  test("an answer for an auto play changed since is dropped, not shown as if it still held", async () => {
    jest.mocked(api.post).mockResolvedValue(answer);
    const queryClient = client();
    const view = await render(row(queryClient, "ticket"));
    await userEvent.setup().press(await screen.findByRole("button", { name: "Test When a ticket is created" }));
    expect(await screen.findByText(/Would take 1 of 3 tickets now/)).toBeTruthy();

    await view.rerender(row(queryClient, "ticket", { ...autoPlay, updated_at: "2026-12-02T00:00:00Z" }));

    expect(screen.queryByText(/Would take/)).toBeNull();
    expect(screen.getByText("Test")).toBeTruthy();
  });

  test("tests the saved auto play and shows what it would take, the rest folded until opened", async () => {
    jest.mocked(api.post).mockResolvedValue({
      auto_play_id: "ap-1",
      checked: 3,
      matched: 1,
      unchecked: false,
      lines: [line({}), line({ ticket_id: "t-2", key: "ACME-2", title: "Old bug", in: false, outcome: "", why: "its type is not Bug" })],
    } satisfies DryRun);
    await renderRow("ticket");
    const user = userEvent.setup();

    await user.press(await screen.findByRole("button", { name: "Test When a ticket is created" }));

    expect(await screen.findByText(/Would take 1 of 3 tickets now\. Nothing was saved or started\./)).toBeTruthy();
    expect(api.post).toHaveBeenCalledWith("/api/plays/dry-run", { workspace_id: "ws-1", play_id: "pl-1", auto_play_id: "ap-1" });
    expect(screen.getByText(/as alice on Studio Mac/)).toBeTruthy();
    expect(screen.queryByText(/its type is not Bug/)).toBeNull();

    await user.press(screen.getByRole("button", { name: "Left out (1)" }));
    expect(screen.getByText(/its type is not Bug/)).toBeTruthy();

    await user.press(screen.getByRole("link", { name: /ACME-1 Fix the login/ }));
    expect(mockPush).toHaveBeenCalledWith("/board/ticket/t-1", { withAnchor: true });
  });
});
