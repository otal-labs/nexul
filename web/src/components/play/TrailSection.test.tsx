import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { TrailSection } from "@/components/play/TrailSection";
import { getComputersKey } from "@/hooks/PairingHooks";
import type { ActivityEntry, Trail } from "@/models/Trail";
import { usePlayRunStore } from "@/stores/playRunStore";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn() },
  errorMessage: vi.fn((error: unknown) => (error as Error)?.message ?? "Something went wrong"),
}));

const readStep: ActivityEntry = {
  kind: "tool_result",
  call_id: "c-1",
  tool: "Read",
  summary: '{"file_path":"main.go"}',
  detail: '{"input":{"file_path":"main.go"},"result":{"type":"tool_result","content":"package main"}}',
  at: "2026-09-18T10:00:00Z",
};
const testStep: ActivityEntry = { kind: "tool_call", call_id: "c-2", tool: "Bash", summary: "go test", at: "2026-09-18T10:00:05Z" };
const replyStep: ActivityEntry = { kind: "text", summary: "Ran tests", detail: "Ran tests, all green.", at: "2026-09-18T10:00:09Z" };

const trail = (overrides: Partial<Trail>): Trail => ({
  id: "tr-1",
  workspace_id: "ws-1",
  play_id: "play-1",
  play_label: "Fix with AI",
  target_type: "ticket",
  target_id: "t-1",
  project_id: "p-1",
  conversation_id: "c-1",
  starter_id: "u-1",
  via: "web",
  selected_memory_ids: ["m-always"],
  custom_instructions: "Keep the sensors as they are.",
  computer_id: "",
  provider: "",
  model: "",
  harness_session_id: "s-1",
  state: "done",
  started_at: new Date(Date.now() - 3 * 60_000).toISOString(),
  ended_at: new Date().toISOString(),
  last_error: "",
  failure_reason: "",
  reply_message_id: "",
  activity: [readStep, replyStep],
  ...overrides,
});

const running = trail({ id: "tr-run", state: "running", ended_at: null, activity: [testStep], started_at: new Date().toISOString() });
vi.mock("@/hooks/useCanActOnTrail", () => ({ useCanActOnTrail: () => true }));

const failed = trail({ id: "tr-fail", state: "failed", last_error: "Harness offline", starter_id: "u-2", activity: [] });

const mockApi = (trails: Trail[]) =>
  vi.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/plays/runs") return { data: trails };
    if (url === "/api/plays/runs/tr-1") return { data: trails.find((t) => t.id === "tr-1") };
    if (url === "/api/plays/runs/tr-run") return { data: trails.find((t) => t.id === "tr-run") };
    if (url === "/api/workspaces/ws-1/people") return { data: { people: [{ user_id: "u-1", login: "oscar97", display_name: "", avatar_url: "" }, { user_id: "u-2", login: "sara", display_name: "", avatar_url: "" }] } };
    if (url === "/api/memories") return { data: [{ id: "m-always", title: "Working in this project", always_included: true }] };
    if (url === "/api/auth/me") return { data: { user: { id: "u-2" } } };
    if (url === "/api/permissions/explain") return { data: { effective: [] } };
    return { data: [] };
  });

const renderSection = () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <MemoryRouter>
      <QueryClientProvider client={client}>
        <TrailSection workspaceId="ws-1" targetType="ticket" targetId="t-1" />
      </QueryClientProvider>
    </MemoryRouter>,
  );
};

const frameBase = { trail_id: "tr-run", play_id: "play-1", target_type: "ticket" as const, target_id: "t-1", ended_at: null, last_error: "" };

beforeEach(() => {
  vi.mocked(api.get).mockReset();
  usePlayRunStore.setState({ frames: {}, steps: {}, activeByTarget: {} });
});

describe("TrailSection", () => {
  it.each([
    ["the starter's own computer", [{ id: "c-mint", name: "oscar-mint" }], true],
    ["a computer the viewer doesn't own", [], false],
  ])("a setup refusal on %s links to its setup: %s", async (_label, computers, offered) => {
    const refused = trail({
      id: "tr-setup", state: "failed", activity: [], computer_id: "c-mint", provider: "codex", failure_reason: "setup_required",
      last_error: "@Agent can't use Codex on oscar-mint until its setup is done — run setup for oscar-mint in Settings → Computers.",
    });
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url === "/api/plays/runs") return { data: [refused] };
      if (url === "/api/pairing/computers") return { data: { computers } };
      return { data: [] };
    });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <MemoryRouter>
        <QueryClientProvider client={client}>
          <TrailSection workspaceId="ws-1" targetType="ticket" targetId="t-1" />
        </QueryClientProvider>
      </MemoryRouter>,
    );

    expect(await screen.findByText(/until its setup is done/)).toBeInTheDocument();
    await waitFor(() => expect(client.getQueryData([getComputersKey])).toBeDefined());
    if (!offered) {
      expect(screen.queryByRole("link", { name: /Set up/ })).not.toBeInTheDocument();
      return;
    }
    expect(await screen.findByRole("link", { name: "Set up oscar-mint" })).toHaveAttribute("href", "/?computers=c-mint&setup=c-mint");
  });

  it("renders nothing when the ticket has no trails", async () => {
    mockApi([]);
    const { container } = renderSection();
    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/plays/runs", expect.anything()));
    expect(container).toBeEmptyDOMElement();
  });

  it("lists one row per trail with its state, latest step, starter, and time", async () => {
    mockApi([running, trail({}), failed]);
    renderSection();

    expect(await screen.findByRole("heading", { name: "Trail" })).toBeInTheDocument();
    const rows = screen.getAllByRole("button");
    expect(rows).toHaveLength(3);
    expect(rows[0]).toHaveTextContent("Fix with AI · go test");
    await waitFor(() => expect(rows[0]).toHaveTextContent("oscar97 · just now"));
    expect(rows[1]).toHaveTextContent("Fix with AI · Done");
    expect(rows[1]).toHaveTextContent("3m ago");
    expect(rows[2]).toHaveTextContent("Failed · Harness offline");
    expect(rows[2]).toHaveTextContent("sara");
    expect(screen.getByRole("img", { name: "running" })).toBeInTheDocument();
    expect(screen.getByRole("img", { name: "done" })).toBeInTheDocument();
    expect(screen.getByRole("img", { name: "failed" })).toBeInTheDocument();
  });

  it("names a starter who has left the workspace in words, on the row and in the dialog", async () => {
    const user = userEvent.setup();
    mockApi([trail({ starter_id: "u-gone" })]);
    renderSection();

    const row = await screen.findByRole("button", { name: /a former member · 3m ago/ });
    await user.click(row);
    await waitFor(() => expect(screen.getByRole("dialog")).toHaveTextContent("Started by a former member from the web"));
  });

  it("opens the trail as a dialog: the run facts, the starter's message, the collapsed turn, and the reply as prose", async () => {
    const user = userEvent.setup();
    mockApi([trail({})]);
    renderSection();

    await user.click(await screen.findByRole("button", { name: /Fix with AI/ }));
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent("Working in this project");
    expect(dialog).toHaveTextContent("Keep the sensors as they are.");
    await waitFor(() => expect(dialog).toHaveTextContent("Started by oscar97 from the web"));
    expect(dialog).not.toHaveTextContent("Read by itself");

    expect(within(dialog).getByText("Started Fix with AI Keep the sensors as they are.", { normalizer: (s) => s.replace(/\s+/g, " ").trim() })).toBeInTheDocument();
    expect(within(dialog).getByText("Ran tests, all green.")).toBeInTheDocument();
    expect(within(dialog).queryByRole("listitem")).not.toBeInTheDocument();

    await user.click(within(dialog).getByRole("button", { name: /^Worked for 3m 0s · explored 1 file/ }));
    expect(within(dialog).getByText("Explored 1 file")).toBeInTheDocument();
    expect(within(dialog).queryByText("Arguments")).not.toBeInTheDocument();

    await user.click(within(dialog).getByRole("button", { name: "main.go" }));
    expect(within(dialog).getByRole("button", { name: "main.go" })).toHaveAttribute("aria-expanded", "true");
    expect(within(dialog).getByText("Arguments")).toBeVisible();
    expect(dialog).toHaveTextContent('"file_path": "main.go"');
    expect(within(dialog).getByText("Result")).toBeVisible();
  });

  it("lists what the run read by itself, each opening its memory, a deleted one as plain text, and nothing when it read nothing", async () => {
    const user = userEvent.setup();
    const found = trail({ found_memories: [{ id: "m-build", title: "Building a ticket", deleted: false }, { id: "m-gone", title: "Old release notes", deleted: true }] });
    mockApi([found]);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <MemoryRouter>
        <QueryClientProvider client={client}>
          <TrailSection workspaceId="ws-1" targetType="ticket" targetId="t-1" />
        </QueryClientProvider>
      </MemoryRouter>,
    );

    await user.click(await screen.findByRole("button", { name: /Fix with AI/ }));
    const dialog = await screen.findByRole("dialog");
    expect(await within(dialog).findByText("Read by itself")).toBeInTheDocument();
    expect(within(dialog).getByRole("link", { name: "Building a ticket" })).toHaveAttribute("href", expect.stringContaining("/memories/p-1/m-build"));
    expect(within(dialog).getByText("Old release notes")).toBeInTheDocument();
    expect(within(dialog).queryByRole("link", { name: "Old release notes" })).not.toBeInTheDocument();
  });

  it("follows live frames: the row's state and latest step change without a refetch", async () => {
    mockApi([running]);
    renderSection();
    expect(await screen.findByRole("img", { name: "running" })).toBeInTheDocument();

    act(() =>
      usePlayRunStore.getState().applyFrame({
        ...frameBase,
        state: "running",
        activity: { kind: "tool_call", call_id: "c-3", tool: "Bash", summary: "gh pr create", at: "2026-09-18T10:00:20Z" },
      }),
    );
    expect(screen.getByRole("button")).toHaveTextContent("Fix with AI · gh pr create");

    act(() => usePlayRunStore.getState().applyFrame({ ...frameBase, state: "interrupted", activity: null, last_error: "stopped by oscar" }));
    expect(screen.getByRole("img", { name: "interrupted" })).toBeInTheDocument();
    expect(screen.getByRole("button")).toHaveTextContent("Interrupted");
  });

  it("an open dialog grows by the live step, replacing the call it completes", async () => {
    const user = userEvent.setup();
    mockApi([running]);
    renderSection();

    await user.click(await screen.findByRole("button", { name: /Fix with AI/ }));
    const dialog = await screen.findByRole("dialog");
    await user.click(await within(dialog).findByRole("button", { name: /^Running go test/ }));
    expect(within(dialog).getAllByRole("listitem")).toHaveLength(1);
    expect(within(within(dialog).getAllByRole("listitem")[0]!).getByRole("img", { name: "running" })).toBeInTheDocument();

    act(() =>
      usePlayRunStore.getState().applyFrame({
        ...frameBase,
        state: "running",
        activity: { ...testStep, kind: "tool_result", detail: '{"input":{"command":"go test"},"result":{"content":"ok"}}' },
      }),
    );
    const steps = within(dialog).getAllByRole("listitem");
    expect(steps).toHaveLength(1);
    expect(steps[0]).toHaveTextContent(/^Ran\s*go test/);
    expect(within(steps[0]!).queryByRole("img", { name: "running" })).not.toBeInTheDocument();
  });
});
