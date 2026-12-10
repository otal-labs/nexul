import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import {
  useActiveTrail,
  useFetchActiveTrails,
  useFetchLatestChoices,
  useFetchPlayRunStats,
  useFetchTrails,
  useRunPlay,
  useStopTrail,
  useThreadTrailBlocks,
  useTicketRunState,
  trailFollower,
} from "@/hooks/TrailHooks";
import type { Trail } from "@/models/Trail";
import { usePlayRunStore } from "@/stores/playRunStore";
import { followFrame, isStale, seeded } from "@/test/followFrame";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn() },
  errorMessage: vi.fn((error: unknown) => (error as Error)?.message ?? "Something went wrong"),
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const trail = (overrides: Partial<Trail> = {}): Trail => ({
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
  selected_memory_ids: [],
  custom_instructions: "",
  computer_id: "",
  provider: "",
  model: "",
  harness_session_id: "",
  state: "done",
  started_at: "2026-09-17T10:00:00Z",
  ended_at: "2026-09-17T10:05:00Z",
  last_error: "",
  failure_reason: "",
  reply_message_id: "",
  activity: [],
  ...overrides,
});

let client: QueryClient;
const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;

beforeEach(() => {
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  usePlayRunStore.setState({ frames: {}, steps: {}, activeByTarget: {} });
  vi.mocked(api.get).mockReset();
  vi.mocked(api.post).mockReset();
});

describe("useFetchTrails / useFetchLatestChoices", () => {
  it("lists a target's trails", async () => {
    vi.mocked(api.get).mockResolvedValue({ data: [trail()] });
    const { result } = renderHook(() => useFetchTrails("ticket", "t-1"), { wrapper });
    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(api.get).toHaveBeenCalledWith("/api/plays/runs", { params: { target_type: "ticket", target_id: "t-1", steps: "last" } });
  });

  it("lists every step only for a thread, which places each run's turns", async () => {
    vi.mocked(api.get).mockResolvedValue({ data: [trail()] });
    const thread = { id: "conv-1", kind: "ticket_thread", ticket_id: "t-1" } as unknown as Parameters<typeof useThreadTrailBlocks>[0];
    renderHook(() => useThreadTrailBlocks(thread), { wrapper });
    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/plays/runs", { params: { target_type: "ticket", target_id: "t-1" } }));
  });

  it("reads the caller's latest choices for a play in a project", async () => {
    vi.mocked(api.get).mockResolvedValue({ data: { memory_ids: ["m-1"], computer_id: "c-1", provider: "claude", model: "sonnet-5" } });
    const { result } = renderHook(() => useFetchLatestChoices("play-1", "p-1"), { wrapper });
    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(api.get).toHaveBeenCalledWith("/api/plays/latest-choices", { params: { play_id: "play-1", project_id: "p-1" } });
  });
});

describe("useRunPlay", () => {
  it("posts the run and puts the returned starting trail at the top of the target's list", async () => {
    const started = trail({ id: "tr-2", state: "starting", ended_at: null });
    client.setQueryData(["getTrails", "ticket", "t-1"], [trail()]);
    vi.mocked(api.get).mockResolvedValue({ data: [trail(), started] });
    vi.mocked(api.post).mockResolvedValue({ data: started });
    const { result } = renderHook(() => useRunPlay(), { wrapper });

    await result.current.mutateAsync({
      playId: "play-1",
      input: {
        target_type: "ticket",
        target_id: "t-1",
        memory_ids: ["m-1"],
        custom_instructions: "go",
        computer_id: "c-1",
        provider: "claude",
        model: "sonnet-5",
        model_options: [{ id: "effort", value: "high" }],
      },
    });

    expect(api.post).toHaveBeenCalledWith("/api/plays/play-1/run", {
      target_type: "ticket",
      target_id: "t-1",
      memory_ids: ["m-1"],
      custom_instructions: "go",
      computer_id: "c-1",
      provider: "claude",
      model: "sonnet-5",
      model_options: [{ id: "effort", value: "high" }],
    });
    expect((client.getQueryData(["getTrails", "ticket", "t-1"]) as Trail[])[0]?.id).toBe("tr-2");
  });

  it("does not toast an api error, leaving it to the dialog", async () => {
    const { toast } = await import("sonner");
    vi.mocked(api.post).mockRejectedValue(new Error("over the ceiling"));
    const { result } = renderHook(() => useRunPlay(), { wrapper });
    await result.current
      .mutateAsync({
        playId: "play-1",
        input: {
          target_type: "ticket",
          target_id: "t-1",
          memory_ids: [],
          custom_instructions: "",
          computer_id: "",
          provider: "",
          model: "",
          model_options: [],
        },
      })
      .catch(() => {});
    await waitFor(() => expect(result.current.isError).toBe(true));
    expect(toast.error).not.toHaveBeenCalled();
  });
});

describe("useStopTrail", () => {
  it("posts the stop and patches the interrupted trail into the cached list", async () => {
    const running = trail({ state: "running", ended_at: null });
    client.setQueryData(["getTrails", "ticket", "t-1"], [running]);
    vi.mocked(api.get).mockResolvedValue({ data: [] });
    vi.mocked(api.post).mockResolvedValue({ data: { ...running, state: "interrupted", last_error: "stopped by onik" } });
    const { result } = renderHook(() => useStopTrail(), { wrapper });

    await result.current.mutateAsync("tr-1");

    expect(api.post).toHaveBeenCalledWith("/api/plays/runs/tr-1/stop");
    expect((client.getQueryData(["getTrails", "ticket", "t-1"]) as Trail[])[0]?.state).toBe("interrupted");
  });
});

describe("useActiveTrail", () => {
  it("returns the fetched active trail, and drops it once a live frame ends it", async () => {
    vi.mocked(api.get).mockResolvedValue({ data: [trail({ state: "running", ended_at: null }), trail({ id: "tr-0" })] });
    const { result } = renderHook(() => useActiveTrail("ticket", "t-1"), { wrapper });
    await waitFor(() => expect(result.current?.id).toBe("tr-1"));

    usePlayRunStore.getState().applyFrame({
      trail_id: "tr-1", play_id: "play-1", target_type: "ticket", target_id: "t-1", state: "done", activity: null, ended_at: null, last_error: "",
    });
    await waitFor(() => expect(result.current).toBeUndefined());
  });
});

describe("useFetchActiveTrails / useTicketRunState", () => {
  const mockBoard = (active: Record<string, string>, waiting?: Record<string, string>) =>
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url === "/api/tickets") return { data: [{ id: "t-1", project_id: "p-1" }, { id: "t-2", project_id: "p-1" }] };
      if (url === "/api/plays/runs/active") return { data: { active, waiting } };
      return { data: [] };
    });

  // Naming every ticket put ~37 bytes per card in the URL, past nginx's header buffer on a big board.
  it("asks once per project, naming the project rather than every ticket on the board", async () => {
    mockBoard({ "t-1": "tr-1" });
    const { result } = renderHook(() => useFetchActiveTrails("p-1"), { wrapper });
    await waitFor(() => expect(result.current.data).toEqual({ active: { "t-1": "tr-1" }, waiting: {}, started: {}, queued: {}, background: {}, background_since: {}, play_labels: {} }));
    expect(api.get).toHaveBeenCalledWith("/api/plays/runs/active", { params: { target_type: "ticket", project_id: "p-1" } });
    expect(api.get).not.toHaveBeenCalledWith("/api/tickets", expect.anything());
  });

  it("reads the on-load answer, then follows live frames without a refetch", async () => {
    mockBoard({ "t-1": "tr-1" });
    const { result } = renderHook(() => ({ t1: useTicketRunState("p-1", "t-1"), t2: useTicketRunState("p-1", "t-2") }), { wrapper });
    await waitFor(() => expect(result.current.t1).toBe("running"));
    expect(result.current.t2).toBeUndefined();

    const base = { play_id: "play-1", target_type: "ticket" as const, activity: null, ended_at: null, last_error: "" };
    usePlayRunStore.getState().applyFrame({ ...base, trail_id: "tr-1", target_id: "t-1", state: "done" });
    usePlayRunStore.getState().applyFrame({ ...base, trail_id: "tr-2", target_id: "t-2", state: "starting" });
    await waitFor(() => expect(result.current.t1).toBeUndefined());
    expect(result.current.t2).toBe("starting");
  });

  it("reports a run stopped on a question as waiting, on load and from a live frame", async () => {
    mockBoard({ "t-1": "tr-1", "t-2": "tr-2" }, { "t-1": "tr-1" });
    const { result } = renderHook(() => ({ t1: useTicketRunState("p-1", "t-1"), t2: useTicketRunState("p-1", "t-2") }), { wrapper });
    await waitFor(() => expect(result.current.t1).toBe("waiting"));
    expect(result.current.t2).toBe("running");

    const base = { play_id: "play-1", target_type: "ticket" as const, activity: null, ended_at: null, last_error: "" };
    usePlayRunStore.getState().applyFrame({ ...base, trail_id: "tr-1", target_id: "t-1", state: "running" });
    usePlayRunStore.getState().applyFrame({ ...base, trail_id: "tr-2", target_id: "t-2", state: "waiting" });
    await waitFor(() => expect(result.current.t1).toBe("running"));
    expect(result.current.t2).toBe("waiting");
  });
});

describe("the trail follower", () => {
  it("writes each run frame into the run store, refetches the run's views, its play's runs and health, and its project's active set only when its state moves, and the run alone when it reads a memory", async () => {
    const client = seeded([
      [["getTrails", "ticket", "t-1"], []],
      [["getTrails", "ticket", "t-1", "steps"], []],
      [["getTrail", "tr-1"], {}],
      [["getActiveTrails", "ticket", "p-1"], {}],
      [["getActiveTrails", "ticket", "p-2"], {}],
      [["getActiveTrails", "doc", "p-1"], {}],
      [["getPlayRuns", "pl-1", true, 5], {}],
      [["getPlayRuns", "pl-2", false, 10], {}],
      [["getWorkspacePlays", "ws-1"], []],
      [["getWorkspacePlays", "ws-2"], []],
    ]);
    const run = { trail_id: "tr-1", play_id: "pl-1", target_type: "ticket", target_id: "t-1", ended_at: null, last_error: "", project_id: "p-1", workspace_id: "ws-1" };
    await followFrame(trailFollower, "play.run", { ...run, state: "running", activity: null }, client);
    expect(usePlayRunStore.getState().activeByTarget["ticket:t-1"]).toBe("tr-1");
    const keys = [["getTrails", "ticket", "t-1"], ["getTrails", "ticket", "t-1", "steps"], ["getTrail", "tr-1"], ["getActiveTrails", "ticket", "p-1"], ["getActiveTrails", "ticket", "p-2"], ["getActiveTrails", "doc", "p-1"], ["getPlayRuns", "pl-1", true, 5], ["getPlayRuns", "pl-2", false, 10], ["getWorkspacePlays", "ws-1"], ["getWorkspacePlays", "ws-2"]];
    expect(keys.map((key) => isStale(client, key))).toEqual([true, true, true, true, false, false, true, false, true, false]);

    const settled = seeded([[["getTrail", "tr-1"], {}]]);
    const activity = { kind: "tool_call", call_id: "c-1", tool: "Read", summary: "main.go", at: "2026-09-18T10:00:00Z" };
    await followFrame(trailFollower, "play.run", { ...run, state: "running", activity }, settled);
    expect(usePlayRunStore.getState().frames["tr-1"]?.activity).toMatchObject({ tool: "Read", summary: "main.go" });
    expect(isStale(settled, ["getTrail", "tr-1"])).toBe(false);

    const read = { kind: "tool_result", call_id: "c-2", tool: "mcp__nexul__memory_get", summary: '{"id":"m-1"}', at: "2026-09-18T10:00:01Z" };
    await followFrame(trailFollower, "play.run", { ...run, state: "running", activity: read }, settled);
    expect(isStale(settled, ["getTrail", "tr-1"])).toBe(true);
  });

  it("refetches the stats of the play whose run changed state, and no other play's", async () => {
    vi.mocked(api.get).mockResolvedValue({ data: {} });
    const { result } = renderHook(() => [useFetchPlayRunStats("ws-1", "pl-1"), useFetchPlayRunStats("ws-1", "pl-2")], { wrapper });
    await waitFor(() => expect(result.current.every((q) => q.isSuccess)).toBe(true));
    const run = { trail_id: "tr-9", play_id: "pl-1", target_type: "ticket", target_id: "t-1", ended_at: null, last_error: "", project_id: "p-1", workspace_id: "ws-1" };

    await followFrame(trailFollower, "play.run", { ...run, state: "done", activity: null }, client);

    const calls = (url: string) => vi.mocked(api.get).mock.calls.filter(([called]) => called === url).length;
    await waitFor(() => expect(calls("/api/workspaces/ws-1/plays/pl-1/stats")).toBe(2));
    expect(calls("/api/workspaces/ws-1/plays/pl-2/stats")).toBe(1);
  });
});
