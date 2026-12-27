import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { computersQuery, pairingFollower, useFetchHarnessProviders, useHarnessReadiness } from "@/hooks/PairingHooks";
import type { Computer } from "@/models/Pairing";
import { followFrame, isStale, seeded } from "@/test/followFrame";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() },
  errorMessage: vi.fn(),
}));

const wrapper = ({ children }: { children: ReactNode }) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
};

// api.get is shared by the resolve call and the presence poll; route by URL.
const mockRoutes = (routes: { resolve: unknown; presence: unknown }) => {
  vi.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/pairing/resolve") return { data: routes.resolve };
    if (url === "/api/pairing/presence") return { data: { computers: routes.presence } };
    throw new Error(`unexpected url ${url}`);
  });
};

beforeEach(() => {
  vi.mocked(api.get).mockReset();
});

describe("useHarnessReadiness", () => {
  it("is ready when the resolved computer is connected", async () => {
    mockRoutes({ resolve: { ok: true, computer_id: "c1" }, presence: { c1: "connected" } });
    const { result } = renderHook(() => useHarnessReadiness(), { wrapper });
    await waitFor(() => expect(result.current).toEqual({ state: "ready", computerId: "c1", harnessProjectId: "", provider: "", model: "", modelOptions: [], passedOver: [] }));
  });

  it("carries the resolved T3 project, provider, model, and model options when ready", async () => {
    mockRoutes({
      resolve: { ok: true, computer_id: "c1", harness_project_id: "t3-home", provider: "claude", model: "sonnet-5", model_options: [{ id: "effort", value: "high" }] },
      presence: { c1: "connected" },
    });
    const { result } = renderHook(() => useHarnessReadiness(), { wrapper });
    await waitFor(() =>
      expect(result.current).toEqual({
        state: "ready", computerId: "c1", harnessProjectId: "t3-home", provider: "claude", model: "sonnet-5", modelOptions: [{ id: "effort", value: "high" }],
        passedOver: [],
      }),
    );
  });

  it("is offline when the resolved computer is not in the connected presence map", async () => {
    mockRoutes({ resolve: { ok: true, computer_id: "c1" }, presence: {} });
    const { result } = renderHook(() => useHarnessReadiness(), { wrapper });
    await waitFor(() =>
      expect(result.current).toEqual({ state: "offline", computerId: "c1", message: "T3 Code on your computer is offline." }),
    );
  });

  it("is offline when the resolved computer is only connecting, not connected", async () => {
    mockRoutes({ resolve: { ok: true, computer_id: "c1" }, presence: { c1: "connecting" } });
    const { result } = renderHook(() => useHarnessReadiness(), { wrapper });
    await waitFor(() =>
      expect(result.current).toEqual({ state: "offline", computerId: "c1", message: "T3 Code on your computer is offline." }),
    );
  });

  it("is ready on a shared computer the server says can take the run, which the presence map never lists", async () => {
    mockRoutes({ resolve: { ok: true, computer_id: "c-shared", shared: true }, presence: { c1: "connecting" } });
    const { result } = renderHook(() => useHarnessReadiness("proj-1"), { wrapper });
    await waitFor(() => expect(result.current).toMatchObject({ state: "ready", computerId: "c-shared" }));
  });

  const awayPass = { computer_id: "c-shared", name: "build-box", why: "offline", text: "build-box is offline" };
  it.each([
    ["offline", [awayPass], { state: "offline", computerId: "c-shared", message: "T3 Code on the computer shared with you is offline. build-box is offline." }],
    ["expired_token", [], { state: "expired", message: "The pairing of the computer shared with you has expired or was revoked. Its owner can pair it again." }],
    ["no_computer_ready", [awayPass], { state: "no_computer_ready", message: "No computer you can use can take a run right now. build-box is offline." }],
  ])("never calls a shared computer yours when it is why the run is refused: %s", async (reason, passed_over, want) => {
    mockRoutes({ resolve: { ok: false, reason, shared: true, passed_over }, presence: {} });
    const { result } = renderHook(() => useHarnessReadiness("proj-1"), { wrapper });
    await waitFor(() => expect(result.current).toMatchObject(want));
  });

  it("offers no re-pair of a shared computer, which only its owner can do", async () => {
    mockRoutes({ resolve: { ok: false, reason: "expired_token", shared: true, passed_over: [] }, presence: {} });
    const { result } = renderHook(() => useHarnessReadiness("proj-1"), { wrapper });
    await waitFor(() => expect(result.current).toBeDefined());
    expect(result.current).not.toHaveProperty("link");
  });

  it("asks for a re-pair when T3 Code refused the resolved computer's session", async () => {
    mockRoutes({ resolve: { ok: true, computer_id: "c1" }, presence: { c1: "rejected" } });
    const { result } = renderHook(() => useHarnessReadiness(), { wrapper });
    await waitFor(() =>
      expect(result.current).toMatchObject({ state: "expired", link: { to: "/agent?computers=" } }),
    );
  });

  it.each([
    ["unpaired", "unpaired", "/agent?computers="],
    ["expired_token", "expired", "/agent?computers="],
    ["needs_location", "needs_location", "/agent?computers="],
    ["no_computer_ready", "no_computer_ready", "/agent?computers="],
    ["setup_required", "no_computer_ready", "/agent?computers="],
  ])("maps the %s refusal to %s with a link to fix it", async (reason, state, to) => {
    mockRoutes({ resolve: { ok: false, reason }, presence: {} });
    const { result } = renderHook(() => useHarnessReadiness(), { wrapper });
    await waitFor(() => expect(result.current).toMatchObject({ state, link: { to } }));
  });

  it("names each computer a refused run passed over, and where it would land when one takes it", async () => {
    const offline = { computer_id: "c1", name: "laptop", why: "offline", text: "laptop is offline" };
    mockRoutes({ resolve: { ok: false, reason: "no_computer_ready", passed_over: [offline, { ...offline, computer_id: "c2", name: "box", text: "box is full (1 of 1 running)" }] }, presence: {} });
    const { result } = renderHook(() => useHarnessReadiness(), { wrapper });
    await waitFor(() =>
      expect(result.current).toMatchObject({ message: "None of your computers can take a run right now. laptop is offline; box is full (1 of 1 running)." }),
    );
  });

  it("links to your computers when a passed-over computer lacks the project, whose checkout the run itself picks", async () => {
    const offline = { computer_id: "c1", name: "laptop", why: "offline", text: "laptop is offline" };
    const missing = { computer_id: "c2", name: "box", why: "no_checkout", text: "box doesn't have this project" };
    mockRoutes({ resolve: { ok: false, reason: "no_computer_ready", passed_over: [offline, missing] }, presence: {} });
    const { result } = renderHook(() => useHarnessReadiness(), { wrapper });
    await waitFor(() =>
      expect(result.current).toMatchObject({ link: { to: "/agent?computers=", label: "Your computers" } }),
    );
  });

  it("passes project_id through to the resolve call when given", async () => {
    mockRoutes({ resolve: { ok: true, computer_id: "c1" }, presence: { c1: "connected" } });
    const { result } = renderHook(() => useHarnessReadiness("proj-1"), { wrapper });
    await waitFor(() => expect(result.current).toEqual({ state: "ready", computerId: "c1", harnessProjectId: "", provider: "", model: "", modelOptions: [], passedOver: [] }));
    expect(api.get).toHaveBeenCalledWith("/api/pairing/resolve", { params: { project_id: "proj-1" } });
  });

  it("asks where a tests play would land, which can be another checkout", async () => {
    mockRoutes({ resolve: { ok: true, computer_id: "c1" }, presence: { c1: "connected" } });
    const { result } = renderHook(() => useHarnessReadiness("proj-1", true), { wrapper });
    await waitFor(() => expect(result.current).toMatchObject({ state: "ready" }));
    expect(api.get).toHaveBeenCalledWith("/api/pairing/resolve", { params: { project_id: "proj-1", tests: true } });
  });

  it("returns undefined while either query is still loading, never flashing offline", () => {
    vi.mocked(api.get).mockImplementation(() => new Promise(() => {}));
    const { result } = renderHook(() => useHarnessReadiness(), { wrapper });
    expect(result.current).toBeUndefined();
  });
});

describe("the pairing follower", () => {
  it("refetches the computers' running counts when a run starts or ends, and not on its steps", async () => {
    const run = { trail_id: "tr-1", play_id: "p-1", target_type: "ticket", target_id: "t-1", activity: null, last_error: "" };
    const client = seeded([[["getComputers"], []]]);
    await followFrame(pairingFollower, "play.run", { ...run, state: "running", ended_at: null }, client);
    expect(isStale(client, ["getComputers"])).toBe(false);
    await followFrame(pairingFollower, "play.run", { ...run, state: "done", ended_at: "2026-10-22T12:00:00Z" }, client);
    expect(isStale(client, ["getComputers"])).toBe(true);
  });

  it("refetches the providers and MCP token of the computer a frame names, and no other computer's", async () => {
    const client = seeded([
      [["getHarnessProviders", "c1"], []],
      [["getHarnessProviders", "c2"], []],
      [["getMCPToken", "c1"], null],
      [["getMCPToken", "c2"], null],
    ]);
    await followFrame(pairingFollower, "computer.setup_confirmed", { computer_id: "c2", user_id: "u1", provider: "codex" }, client);
    await followFrame(pairingFollower, "personal_access_token.minted", { token_id: "tok-1", user_id: "u1", name: "Nexul MCP", computer_id: "c2" }, client);
    await followFrame(pairingFollower, "personal_access_token.revoked", { token_id: "tok-2", user_id: "u1", name: "CI" }, client);
    const keys = [["getHarnessProviders", "c1"], ["getHarnessProviders", "c2"], ["getMCPToken", "c1"], ["getMCPToken", "c2"]];
    expect(keys.map((key) => isStale(client, key))).toEqual([false, true, false, true]);
  });

  it("refetches the computer rows, whose skills_outdated lights the settings dot, when a setup turn confirms or withdraws a provider", async () => {
    for (const topic of ["computer.setup_confirmed", "computer.setup_unconfirmed"]) {
      const client = seeded([[["getComputers"], []]]);
      await followFrame(pairingFollower, topic, { computer_id: "c1", user_id: "u1", provider: "codex" }, client);
      expect(isStale(client, ["getComputers"])).toBe(true);
    }
  });

  it.each(["computer.paired", "computer.removed"])("refetches the computer rows and readiness on %s", async (topic) => {
    const client = seeded([
      [["getComputers"], []],
      [["getHarnessResolve", null], {}],
    ]);
    await followFrame(pairingFollower, topic, { computer_id: "c1", user_id: "u1" }, client);
    expect([isStale(client, ["getComputers"]), isStale(client, ["getHarnessResolve", null])]).toEqual([true, true]);
  });

  it("refetches the computer rows and readiness when a computer's runner connects", async () => {
    const client = seeded([
      [["getComputers"], []],
      [["getHarnessResolve", "proj-1"], {}],
    ]);
    await followFrame(pairingFollower, "runner.personal_changed", { computer_id: "c1", user_id: "u1", state: "connected" }, client);
    expect([isStale(client, ["getComputers"]), isStale(client, ["getHarnessResolve", "proj-1"])]).toEqual([true, true]);
  });

  it("refetches the computer rows, readiness and that computer's providers when its facts change", async () => {
    const client = seeded([
      [["getComputers"], []],
      [["getHarnessResolve", "proj-1"], {}],
      [["getHarnessProviders", "c1"], []],
      [["getHarnessProviders", "c2"], []],
    ]);
    await followFrame(pairingFollower, "computer.facts_changed", { computer_id: "c1", user_id: "u1", facts_at: "2026-10-10T12:00:00Z" }, client);
    const keys = [["getComputers"], ["getHarnessResolve", "proj-1"], ["getHarnessProviders", "c1"], ["getHarnessProviders", "c2"]];
    expect(keys.map((key) => isStale(client, key))).toEqual([true, true, true, false]);
  });

  it.each(["computer.placement_changed", "computer.grant_changed"])("refetches readiness on %s, the frames that say a shared computer came, went or is no longer theirs", async (topic) => {
    const client = seeded([
      [["getComputers"], []],
      [["getHarnessResolve", "proj-1"], {}],
    ]);
    await followFrame(pairingFollower, topic, { user_id: "u1" }, client);
    expect([isStale(client, ["getComputers"]), isStale(client, ["getHarnessResolve", "proj-1"])]).toEqual([true, true]);
  });

  it("patches a computer's presence from the frame without a refetch, and drops it once nothing holds it", async () => {
    const client = seeded([[["getPairingPresence"], { c1: "connecting", c2: "connected" }]]);
    await followFrame(pairingFollower, "computer.presence_changed", { computer_id: "c1", user_id: "u1", state: "connected" }, client);
    expect(client.getQueryData(["getPairingPresence"])).toEqual({ c1: "connected", c2: "connected" });
    await followFrame(pairingFollower, "computer.presence_changed", { computer_id: "c2", user_id: "u1", state: "" }, client);
    expect(client.getQueryData(["getPairingPresence"])).toEqual({ c1: "connected" });
    expect(isStale(client, ["getPairingPresence"])).toBe(false);
  });
});

describe("useFetchHarnessProviders", () => {
  it("asks no computer whose session has expired, which the server would refuse, and fails as a refusal would", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    client.setQueryData(computersQuery.queryKey, [{ id: "c1", token_expires_at: "2020-01-01T00:00:00Z" } as Computer]);
    const { result } = renderHook(() => useFetchHarnessProviders("c1"), {
      wrapper: ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>,
    });
    await waitFor(() => expect(result.current.isError).toBe(true));
    expect(api.get).not.toHaveBeenCalled();
  });
});
