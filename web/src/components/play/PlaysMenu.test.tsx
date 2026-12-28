import { act, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { PlaysMenu } from "@/components/play/PlaysMenu";
import type { ListedPlay } from "@/models/Play";
import type { Trail } from "@/models/Trail";
import { usePlayRunStore } from "@/stores/playRunStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { renderWithClient, testClient } from "@/test/renderWithClient";
import { makeTrail } from "@/test/makeTrail";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn() },
  errorMessage: vi.fn((error: unknown) => (error as Error)?.message ?? "Something went wrong"),
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const docPlay: ListedPlay = {
  id: "play-doc",
  workspace_id: "ws-1",
  label: "To tickets via AI",
  type: "doc",
  description: "Turns this doc into backlog tickets",
  instructions: "",
  enabled: true,
  show_when_stage: null,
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
  play_id: "play-doc",
  play_label: "To tickets via AI",
  target_type: "doc",
  target_id: "doc-1",
  project_id: "p-1",
  conversation_id: "c-1",
  starter_id: starterId,
  state: "running",
});

interface Scenario {
  permissions?: string[];
  plays?: ListedPlay[];
  resolve?: unknown;
  presence?: Record<string, string>;
  trails?: Trail[];
}

const mockApi = ({
  permissions = ["plays:run", "docs:thread"],
  plays = [docPlay],
  resolve = { ok: true, computer_id: "c-1" },
  presence = { "c-1": "connected" },
  trails = [],
}: Scenario) =>
  vi.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/workspaces/ws-1/me") return { data: { role_name: "Member", permissions } };
    if (url === "/api/auth/me") return { data: { user: { id: "u-me", login: "me" } } };
    if (url === "/api/workspaces/ws-1/plays/applicable") return { data: plays };
    if (url === "/api/pairing/resolve") return { data: resolve };
    if (url === "/api/pairing/presence") return { data: { computers: presence } };
    if (url === "/api/pairing/computers") return { data: { computers: [{ id: "c-1", name: "Oscar's PC" }] } };
    if (url === "/api/pairing/computers/c-1/providers") return { data: { providers: [] } };
    if (url === "/api/plays/runs") return { data: trails };
    if (url === "/api/plays/latest-choices")
      return { data: { memory_ids: [], computer_id: "", provider: "", model: "" } };
    if (url === "/api/memories") return { data: [] };
    if (url === "/api/statuses") return { data: [] };
    return { data: [] };
  });

const renderMenu = (client = testClient()) =>
  renderWithClient(
    <MemoryRouter>
      <PlaysMenu workspaceId="ws-1" projectId="p-1" docId="doc-1" />
    </MemoryRouter>,
    client,
  );

// A hidden menu looks the same as one still loading, so wait until every answer is in and drawn.
const renderAnsweredMenu = async () => {
  const client = testClient();
  renderMenu(client);
  await waitFor(() => {
    expect(api.get).toHaveBeenCalledWith("/api/workspaces/ws-1/plays/applicable", expect.anything());
    expect(client.isFetching()).toBe(0);
  });
  await act(async () => {});
};

beforeEach(() => {
  vi.mocked(api.get).mockReset();
  vi.mocked(api.post).mockReset();
  usePlayRunStore.setState({ frames: {}, steps: {}, activeByTarget: {} });
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

describe("PlaysMenu", () => {
  it("opens the location question when none of the person's computers has the project", async () => {
    const user = userEvent.setup();
    mockApi({ resolve: { ok: false, reason: "needs_location" }, presence: {} });
    const base = vi.mocked(api.get).getMockImplementation()!;
    vi.mocked(api.get).mockImplementation(async (...args: Parameters<typeof api.get>) => {
      if (args[0] === "/api/memories") return { data: [] };
      return base(...args);
    });
    renderMenu();
    await user.click(await screen.findByRole("button", { name: /Plays/ }));
    const run = await screen.findByRole("button", { name: /To tickets via AI/ });
    await waitFor(() => expect(run).toBeEnabled());
    await user.click(run);
    expect(await screen.findByText(/None of your computers has this project yet/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Run To tickets via AI" })).toBeDisabled();
  });

  it("offers a play its own rule lets the viewer run, without plays:run in the workspace", async () => {
    mockApi({ permissions: ["docs:thread"] });
    renderMenu();
    expect(await screen.findByRole("button", { name: /Plays/ })).toBeInTheDocument();
  });

  it("is hidden when the viewer can run no applicable play", async () => {
    mockApi({ plays: [{ ...docPlay, can_run: false }] });
    await renderAnsweredMenu();
    expect(screen.queryByRole("button", { name: /Plays/ })).not.toBeInTheDocument();
  });

  it("is hidden without docs:thread", async () => {
    mockApi({ permissions: ["plays:run"] });
    await renderAnsweredMenu();
    expect(screen.queryByRole("button", { name: /Plays/ })).not.toBeInTheDocument();
  });

  it("lists the doc plays only, fetched with type doc", async () => {
    const user = userEvent.setup();
    mockApi({});
    renderMenu();

    await user.click(await screen.findByRole("button", { name: /Plays/ }));
    expect(api.get).toHaveBeenCalledWith("/api/workspaces/ws-1/plays/applicable", {
      params: { project_id: "p-1", type: "doc" },
    });
    expect(await screen.findByRole("button", { name: /To tickets via AI/ })).toBeInTheDocument();
    expect(screen.getByText("Turns this doc into backlog tickets")).toBeInTheDocument();
  });

  it("shows the readiness reason once and disables the rows", async () => {
    const user = userEvent.setup();
    mockApi({ resolve: { ok: false, reason: "unpaired" } });
    renderMenu();

    await user.click(await screen.findByRole("button", { name: /Plays/ }));
    expect(await screen.findAllByText("No computer is paired to run plays.")).toHaveLength(1);
    expect(screen.getByRole("link", { name: "Add a computer" })).toHaveAttribute("href", "/acme/agent?computers=");
    expect(screen.getByRole("button", { name: /To tickets via AI/ })).toBeDisabled();
  });

  it("says under a play why its own model blocks it while the project can run", async () => {
    const user = userEvent.setup();
    mockApi({ plays: [{ ...docPlay, repository: "tests", model: { provider: "claude", model: "opus", options: [] } }] });
    const base = vi.mocked(api.get).getMockImplementation()!;
    vi.mocked(api.get).mockImplementation(async (...args: Parameters<typeof api.get>) => {
      const params = (args[1] as { params?: Record<string, unknown> } | undefined)?.params;
      if (args[0] !== "/api/pairing/resolve" || !params?.tests) return base(...args);
      const text = params.model ? "Oscar's PC doesn't offer opus" : "Oscar's PC has no tests checkout";
      return { data: { ok: false, passed_over: [{ computer_id: "c-1", name: "Oscar's PC", why: "no_model", text }] } };
    });
    renderMenu();

    await user.click(await screen.findByRole("button", { name: /Plays/ }));
    const row = await screen.findByRole("button", { name: /To tickets via AI/ });
    const reason = "None of your computers can take a run right now. Oscar's PC doesn't offer opus.";
    expect(await screen.findByText(reason)).toBeVisible();
    expect(row).toBeDisabled();
    expect(row).not.toHaveAttribute("title");
    expect(row).toHaveAccessibleDescription(reason);
    expect(screen.getByRole("link", { name: "Your computers" })).toBeInTheDocument();
  });

  it("says a row is checking, not blocked without a word, while readiness loads", async () => {
    const user = userEvent.setup();
    mockApi({});
    const base = vi.mocked(api.get).getMockImplementation()!;
    vi.mocked(api.get).mockImplementation(async (...args: Parameters<typeof api.get>) => {
      if (args[0] === "/api/pairing/resolve") return new Promise(() => {});
      return base(...args);
    });
    renderMenu();

    await user.click(await screen.findByRole("button", { name: /Plays/ }));
    expect(await screen.findByText("Checking where it can run…")).toBeVisible();
  });

  it("shows 'a run is in progress' once while a trail is active, with no Stop row for another starter", async () => {
    const user = userEvent.setup();
    mockApi({ trails: [runningTrail("u-other")] });
    renderMenu();

    await user.click(await screen.findByRole("button", { name: /Plays/ }));
    expect(await screen.findAllByText("a run is in progress")).toHaveLength(1);
    expect(screen.getByRole("button", { name: /To tickets via AI/ })).toBeDisabled();
    expect(screen.queryByRole("button", { name: /Stop/ })).not.toBeInTheDocument();
  });

  it("gives the starter a Stop row for the active trail", async () => {
    const user = userEvent.setup();
    mockApi({ trails: [runningTrail("u-me")] });
    vi.mocked(api.post).mockResolvedValue({ data: { ...runningTrail("u-me"), state: "interrupted" } });
    renderMenu();

    await user.click(await screen.findByRole("button", { name: /Plays/ }));
    await user.click(await screen.findByRole("button", { name: /Stop To tickets via AI/ }));
    expect(api.post).toHaveBeenCalledWith("/api/plays/runs/tr-1/stop");
  });

  it("gives a plays:write holder a Stop row even without starting the run", async () => {
    const user = userEvent.setup();
    mockApi({ permissions: ["plays:run", "docs:thread", "plays:write"], trails: [runningTrail("u-other")] });
    renderMenu();

    await user.click(await screen.findByRole("button", { name: /Plays/ }));
    expect(await screen.findByRole("button", { name: /Stop To tickets via AI/ })).toBeInTheDocument();
  });

  it("choosing a play opens the run dialog for the doc target", async () => {
    const user = userEvent.setup();
    mockApi({});
    renderMenu();

    await user.click(await screen.findByRole("button", { name: /Plays/ }));
    await user.click(await screen.findByRole("button", { name: /To tickets via AI/ }));

    expect(await screen.findByRole("dialog")).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "To tickets via AI" })).toBeInTheDocument();
  });

  it("flips to 'a run is in progress' from a live play.run frame keyed on the doc target", async () => {
    const user = userEvent.setup();
    mockApi({ trails: [{ ...runningTrail("u-other"), state: "done", ended_at: "2026-09-17T10:05:00Z" }] });
    renderMenu();

    await user.click(await screen.findByRole("button", { name: /Plays/ }));
    expect(await screen.findByRole("button", { name: /To tickets via AI/ })).toBeEnabled();

    usePlayRunStore.getState().applyFrame({
      trail_id: "tr-1", play_id: "play-doc", target_type: "doc", target_id: "doc-1", state: "running", activity: null, ended_at: null, last_error: "",
    });
    expect(await screen.findByText("a run is in progress")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /To tickets via AI/ })).toBeDisabled();
  });
});
