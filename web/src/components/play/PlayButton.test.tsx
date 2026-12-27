import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { PlayButton } from "@/components/play/PlayButton";
import type { ListedPlay } from "@/models/Play";
import type { Trail } from "@/models/Trail";
import { usePlayRunStore } from "@/stores/playRunStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { renderWithClient } from "@/test/renderWithClient";
import { makeTrail } from "@/test/makeTrail";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn() },
  errorMessage: vi.fn((error: unknown) => (error as Error)?.message ?? "Something went wrong"),
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const play: ListedPlay = {
  id: "play-1",
  workspace_id: "ws-1",
  label: "Fix with AI",
  type: "ticket",
  description: "Implement the ticket and open a PR",
  instructions: "",
  enabled: true,
  show_when_stage: "progress",
  excluded_project_ids: [],
  repository: "app",
  builtin_key: "",
  created_by: "u-1",
  created_at: "",
  updated_at: "",
  can_run: true,
};

const runningTrail = (starterId: string): Trail => makeTrail({
  id: "tr-1",
  workspace_id: "ws-1",
  play_id: "play-1",
  play_label: "Fix with AI",
  target_type: "ticket",
  target_id: "t-1",
  project_id: "p-1",
  conversation_id: "c-1",
  starter_id: starterId,
  state: "running",
});

interface Scenario {
  permissions?: string[];
  resolve?: unknown;
  presence?: Record<string, string>;
  trails?: Trail[];
  links?: { project_id: string; computer_id: string; harness_project_id: string }[];
}

const mockApi = ({ permissions = ["plays:run"], resolve = { ok: true, computer_id: "c-1" }, presence = { "c-1": "connected" }, trails = [], links = [] }: Scenario) =>
  vi.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/workspaces/ws-1/me") return { data: { role_name: "Member", permissions } };
    if (url === "/api/auth/me") return { data: { user: { id: "u-me", login: "me" } } };
    if (url === "/api/pairing/resolve") return { data: resolve };
    if (url === "/api/pairing/presence") return { data: { computers: presence } };
    if (url === "/api/pairing/computers") return { data: { computers: [{ id: "c-1", name: "Oscar's PC" }] } };
    if (url === "/api/pairing/computers/c-1/providers") return { data: { providers: [] } };
    if (url === "/api/plays/runs") return { data: trails };
    if (url === "/api/plays/runs/tr-1") return { data: trails[0] };
    if (url === "/api/pairing/projects") return { data: { links } };
    if (url === "/api/plays/latest-choices")
      return { data: { memory_ids: [], computer_id: "", provider: "", model: "" } };
    return { data: [] };
  });

const renderButton = (shown: ListedPlay = play) => renderWithClient(<PlayButton play={shown} projectId="p-1" targetType="ticket" targetId="t-1" />);

beforeEach(() => {
  vi.mocked(api.get).mockReset();
  vi.mocked(api.post).mockReset();
  usePlayRunStore.setState({ frames: {}, steps: {}, activeByTarget: {} });
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

describe("PlayButton", () => {
  it("opens the location question when none of the person's computers has the project", async () => {
    const user = userEvent.setup();
    mockApi({ resolve: { ok: false, reason: "needs_location" }, presence: {} });
    const base = vi.mocked(api.get).getMockImplementation()!;
    vi.mocked(api.get).mockImplementation(async (...args: Parameters<typeof api.get>) => {
      if (args[0] === "/api/memories") return { data: [] };
      return base(...args);
    });
    renderButton();
    const run = await screen.findByRole("button", { name: "Fix with AI" });
    await waitFor(() => expect(run).toBeEnabled());
    await user.click(run);
    expect(await screen.findByText(/None of your computers has this project yet/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Run Fix with AI" })).toBeDisabled();
  });

  it("gates a tests play on where a tests run lands, not where an app run would", async () => {
    mockApi({ resolve: { ok: false, reason: "no_computer_ready" } });
    const base = vi.mocked(api.get).getMockImplementation()!;
    vi.mocked(api.get).mockImplementation(async (...args: Parameters<typeof api.get>) => {
      if (args[0] === "/api/pairing/resolve" && (args[1]?.params as { tests?: boolean } | undefined)?.tests) return { data: { ok: true, computer_id: "c-1" } };
      return base(...args);
    });
    renderButton({ ...play, repository: "tests" });
    await waitFor(() => expect(screen.getByRole("button", { name: "Fix with AI" })).toBeEnabled());
  });

  it.each([
    { why: "no_model", text: "Oscar's PC doesn't offer gone-1", others: { ok: true, computer_id: "c-1" }, enabled: true },
    { why: "setup_required", text: "Oscar's PC isn't set up for Codex", others: { ok: true, computer_id: "c-1" }, enabled: true },
    { why: "setup_required", text: "Oscar's PC isn't set up for Codex", others: { ok: false, reason: "no_computer_ready" }, enabled: false },
  ])("a play whose own model can't run ($why) is enabled $enabled, as another model could run or not", async ({ why, text, others, enabled }) => {
    mockApi({ resolve: others });
    const base = vi.mocked(api.get).getMockImplementation()!;
    vi.mocked(api.get).mockImplementation(async (...args: Parameters<typeof api.get>) => {
      if (args[0] === "/api/pairing/resolve" && (args[1]?.params as { model?: string } | undefined)?.model === "gone-1") {
        return { data: { ok: false, reason: "no_computer_ready", passed_over: [{ computer_id: "c-1", name: "Oscar's PC", why, text }] } };
      }
      return base(...args);
    });
    renderButton({ ...play, model: { provider: "claude", model: "gone-1" } });
    const button = await screen.findByRole("button", { name: "Fix with AI" });
    if (enabled) await waitFor(() => expect(button).toBeEnabled());
    if (!enabled) await waitFor(() => expect(button).toHaveAttribute("title", expect.stringContaining(text)));
    expect(button.hasAttribute("disabled")).toBe(!enabled);
  });

  it("shows for a play whose own rule allows Run, without plays:run in the workspace", async () => {
    mockApi({ permissions: ["plays:read"] });
    renderButton();
    await waitFor(() => expect(screen.getByRole("button", { name: "Fix with AI" })).toBeEnabled());
  });

  it("is hidden for a play the viewer can't run, whatever the workspace holds", async () => {
    mockApi({ permissions: ["plays:run"] });
    renderButton({ ...play, can_run: false });
    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/workspaces/ws-1/me"));
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });

  it("is disabled with the readiness reason when no harness is paired", async () => {
    mockApi({ resolve: { ok: false, reason: "unpaired" } });
    renderButton();
    await waitFor(() => expect(screen.getByRole("button", { name: "Fix with AI" })).toHaveAccessibleDescription("No computer is paired to run plays."));
    expect(screen.getByRole("button", { name: "Fix with AI" })).toBeDisabled();
  });


  it.each([
    ["offline", { ok: true, computer_id: "c-1" }, "T3 Code on your computer is offline."],
    ["expired", { ok: false, reason: "expired_token" }, "Your computer's pairing has expired or was revoked."],
    [
      "one of several that can't take it",
      { ok: false, reason: "no_computer_ready", passed_over: [{ computer_id: "c-1", name: "laptop", why: "offline", text: "laptop is offline" }] },
      "None of your computers can take a run right now. laptop is offline.",
    ],
  ])("is disabled with the reason when the computer a run would land on is %s", async (_, resolve, reason) => {
    mockApi({ resolve, presence: {}, links: [{ project_id: "p-1", computer_id: "c-1", harness_project_id: "t3-app" }] });
    renderButton();
    await waitFor(() => expect(screen.getByRole("button", { name: "Fix with AI" })).toHaveAccessibleDescription(reason));
    expect(screen.getByRole("button", { name: "Fix with AI" })).toBeDisabled();
  });

  it("opens the run with no Stop when someone else's run of this play is active", async () => {
    mockApi({ trails: [runningTrail("u-other")] });
    renderButton();
    await waitFor(() => expect(screen.getByRole("button", { name: "Fix with AI" })).toHaveAccessibleDescription("Open this run"));
    expect(screen.getByRole("button", { name: "Fix with AI" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: "Stop Fix with AI" })).not.toBeInTheDocument();
  });

  it("shows the running button with Stop to the starter, and Stop posts the stop", async () => {
    const user = userEvent.setup();
    mockApi({ trails: [runningTrail("u-me")] });
    vi.mocked(api.post).mockResolvedValue({ data: { ...runningTrail("u-me"), state: "interrupted" } });
    renderButton();

    const open = await screen.findByRole("button", { name: "Fix with AI", description: "Open this run" });
    await user.click(open);
    expect(await screen.findByRole("dialog")).toBeInTheDocument();
    expect(api.post).not.toHaveBeenCalled();
    await user.keyboard("{Escape}");
    await user.click(screen.getByRole("button", { name: "Stop Fix with AI" }));
    expect(api.post).toHaveBeenCalledWith("/api/plays/runs/tr-1/stop");
  });

  it("reads Answer when the run stopped on a question, and opens the trail with the card", async () => {
    const user = userEvent.setup();
    const waiting: Trail = {
      ...runningTrail("u-me"),
      state: "waiting",
      question: { request_id: "req-1", questions: [{ id: "q1", text: "Proceed?", options: [{ label: "Yes" }] }], asked_at: "2026-09-17T10:01:00Z" },
    };
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url === "/api/workspaces/ws-1/me") return { data: { role_name: "Member", permissions: ["plays:run"] } };
      if (url === "/api/auth/me") return { data: { user: { id: "u-me", login: "me" } } };
      if (url === "/api/pairing/resolve") return { data: { ok: true, computer_id: "c-1" } };
      if (url === "/api/pairing/presence") return { data: { computers: { "c-1": "connected" } } };
      if (url === "/api/plays/runs") return { data: [waiting] };
      if (url === "/api/plays/runs/tr-1") return { data: waiting };
      return { data: [] };
    });
    renderButton();

    const button = await screen.findByRole("button", { name: "Answer" });
    expect(screen.getByRole("button", { name: "Stop Fix with AI" })).toBeInTheDocument();
    await user.click(button);
    expect(await screen.findByRole("heading", { name: "Proceed?" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Send answer" })).toBeInTheDocument();
  });

  it("a sibling play stays disabled with the waiting reason while another play's run waits", async () => {
    mockApi({ trails: [{ ...runningTrail("u-other"), play_id: "play-other", state: "waiting" }] });
    renderButton();
    await waitFor(() => expect(screen.getByRole("button", { name: "Fix with AI" })).toHaveAccessibleDescription("a run is waiting for an answer"));
    expect(screen.getByRole("button", { name: "Fix with AI" })).toBeDisabled();
  });

  it("gives a sibling play no Stop while the viewer's own run of another play is in progress", async () => {
    mockApi({ permissions: ["plays:run", "plays:write"], trails: [{ ...runningTrail("u-me"), play_id: "play-other", play_label: "Interview" }] });
    renderButton();
    await waitFor(() => expect(screen.getByRole("button", { name: "Fix with AI" })).toHaveAccessibleDescription("a run is in progress"));
    expect(screen.getByRole("button", { name: "Fix with AI" })).toBeDisabled();
    expect(screen.queryByRole("button", { name: "Stop Fix with AI" })).not.toBeInTheDocument();
  });

  it("shows Stop to a plays:write holder who did not start the run", async () => {
    mockApi({ permissions: ["plays:run", "plays:write"], trails: [runningTrail("u-other")] });
    renderButton();
    expect(await screen.findByRole("button", { name: "Stop Fix with AI" })).toBeInTheDocument();
  });

  it("is enabled when the harness is ready and nothing runs, and opens the run dialog", async () => {
    const user = userEvent.setup();
    mockApi({});
    renderButton();
    const button = await screen.findByRole("button", { name: "Fix with AI" });
    await waitFor(() => expect(button).toBeEnabled());

    await user.click(button);
    expect(await screen.findByRole("dialog")).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Fix with AI" })).toBeInTheDocument();
  });

  it("flips to running from a live frame without a refetch of readiness", async () => {
    mockApi({ trails: [{ ...runningTrail("u-other"), state: "done", ended_at: "2026-09-17T10:05:00Z" }] });
    renderButton();
    const button = await screen.findByRole("button", { name: "Fix with AI" });
    await waitFor(() => expect(button).toBeEnabled());

    usePlayRunStore.getState().applyFrame({
      trail_id: "tr-1", play_id: "play-1", target_type: "ticket", target_id: "t-1", state: "running", activity: null, ended_at: null, last_error: "",
    });
    await waitFor(() => expect(screen.getByRole("button", { name: "Fix with AI" })).toHaveAccessibleDescription("Open this run"));
  });
});
