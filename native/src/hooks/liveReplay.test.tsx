import { focusManager, QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react-native";
import type { ReactNode } from "react";
import { AppState, type AppStateStatus } from "react-native";

import { api } from "@/api/client";
import { useFetchAccessReview } from "@/hooks/AccessReviewHooks";
import { useFetchMessages } from "@/hooks/ChatHooks";
import { useFetchDeployLog } from "@/hooks/DeployHooks";
import { useFetchTrail } from "@/hooks/TrailHooks";
import { useLiveEvents } from "@/hooks/useLiveEvents";
import { myRoleQuery } from "@/hooks/WorkspaceHooks";
import { useSessionStore } from "@/stores/sessionStore";

jest.mock("expo-secure-store", () => ({ getItem: () => null, setItem: jest.fn(), deleteItemAsync: jest.fn() }));
jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn() } }));

class FakeSocket {
  static all: FakeSocket[] = [];
  onopen: ((ev: unknown) => void) | null = null;
  onmessage: ((ev: { data: string }) => void) | null = null;
  readyState = 0;
  close = () => undefined;
  constructor() {
    FakeSocket.all.push(this);
  }
}

// What the server holds, and the answers it has already written but that are still on their way to the phone.
let world: Record<string, unknown>;
let onTheWay: (() => void)[];
let holding: boolean;
let listeners: ((status: AppStateStatus) => void)[];
let gets: string[];

beforeEach(() => {
  [world, onTheWay, holding, listeners, gets] = [{}, [], false, [], []];
  FakeSocket.all = [];
  global.WebSocket = FakeSocket as unknown as typeof WebSocket;
  jest.mocked(api.post).mockReset().mockResolvedValue({ ticket: "wst_a" });
  jest.mocked(api.get).mockImplementation((url: string) => {
    gets.push(url);
    const path = url.split("?")[0] ?? "";
    const answer: unknown = structuredClone(world[url] ?? (url.includes("after=") ? [] : world[path]));
    if (!holding) return Promise.resolve(answer);
    return new Promise((resolve) => onTheWay.push(() => resolve(answer)));
  });
  Object.assign(AppState, { currentState: "active" });
  jest.spyOn(AppState, "addEventListener").mockImplementation((_, listener) => {
    listeners.push(listener as (status: AppStateStatus) => void);
    return { remove: jest.fn() };
  });
  useSessionStore.getState().signIn("https://nexul.example.com", "ses_a");
});

afterEach(() => {
  jest.restoreAllMocks();
  focusManager.setFocused(undefined);
});

const socketCount = (count: number) => waitFor(() => expect(FakeSocket.all).toHaveLength(count), { timeout: 3000 });
const openSocket = () => act(async () => FakeSocket.all.at(-1)?.onopen?.({}));
const arrive = (topic: string, payload: unknown) => FakeSocket.all.at(-1)?.onmessage?.({ data: JSON.stringify({ topic, type: "event", payload }) });
// The frames that arrive together are followed once the tasks waiting behind them have run.
const followed = (deliverFrames: () => void) =>
  act(async () => {
    deliverFrames();
    await new Promise((resolve) => setTimeout(resolve, 0));
  });
const frame = (topic: string, payload: unknown) => followed(() => arrive(topic, payload));
const deliver = async () => {
  holding = false;
  await act(async () => onTheWay.splice(0).forEach((arrive) => arrive()));
};

const mount = async <T,>(useRead: () => { data: T | undefined }) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const { result } = await renderHook(() => (useLiveEvents(), useRead()), {
    wrapper: ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>,
  });
  await socketCount(1);
  await openSocket();
  return { client, shown: () => result.current.data };
};

const rolePath = "/api/workspaces/w1/me";
const useRole = () => useQuery(myRoleQuery.options("w1"));
const threadPath = "/api/chat/conversations/c1/messages";
const message = (id: string) => ({ id, conversation_id: "c1", author_id: "u2", author_kind: "user", body: id, mentions: null, created_at: `2026-01-01T00:00:0${id.slice(1)}Z`, updated_at: "2026-01-01T00:00:00Z" });

describe("a frame that lands while its query is being read", () => {
  test("a permission taken away during the first read is gone once it answers", async () => {
    holding = true;
    world[rolePath] = { permissions: ["tickets:write"] };
    const { shown } = await mount(useRole);

    world[rolePath] = { permissions: [] };
    await frame("role.updated", { workspace_id: "w1" });
    await deliver();

    await waitFor(() => expect(shown()).toEqual({ permissions: [] }));
  });

  test.each([
    ["the thread's first read", true],
    ["a refetch of the thread", false],
  ])("a message that arrives during %s stays in the thread", async (_, first) => {
    holding = first;
    world[threadPath] = [message("m1")];
    const { client, shown } = await mount(() => useFetchMessages("c1"));
    if (!first) {
      await waitFor(() => expect(shown()).toHaveLength(1));
      holding = true;
      await act(async () => void client.invalidateQueries());
    }

    world[threadPath] = [message("m1"), message("m2")];
    await frame("chat.message.created", { message: message("m2"), workspace_id: "w1" });
    await deliver();

    await waitFor(() => expect(client.isFetching()).toBe(0));
    await waitFor(() => expect(shown()?.map((m) => m.id)).toEqual(["m1", "m2"]));
  });

  test("a run's steps the read already holds are not listed twice", async () => {
    const step = (n: number) => ({ kind: "text", summary: `step ${n}`, detail: "", at: `2026-01-01T00:00:0${n}Z` });
    holding = true;
    world["/api/plays/runs/r1"] = { id: "r1", state: "running", activity: [step(1), step(2)] };
    const { shown } = await mount(() => useFetchTrail("r1"));

    for (const n of [1, 2]) await frame("play.run", { trail_id: "r1", workspace_id: "w1", target_type: "ticket", target_id: "t1", state: "running", activity: step(n) });
    await deliver();

    await waitFor(() => expect(shown()?.activity.map((s) => s.summary)).toEqual(["step 1", "step 2"]));
  });

  test("a call that ends after a newer one began shows its result in an open run", async () => {
    const call = (id: string, kind = "tool_call") => ({ kind, call_id: id, tool: "Bash", summary: id, at: "2026-01-01T00:00:01Z" });
    world["/api/plays/runs/r1"] = { id: "r1", state: "running", activity: [call("a"), call("b")] };
    const { shown } = await mount(() => useFetchTrail("r1"));
    await waitFor(() => expect(shown()?.activity).toHaveLength(2));

    await frame("play.run", { trail_id: "r1", workspace_id: "w1", target_type: "ticket", target_id: "t1", state: "running", activity: call("b"), changed: call("a", "tool_result") });

    await waitFor(() => expect(shown()?.activity.map((s) => s.kind)).toEqual(["tool_result", "tool_call"]));
  });

  test("log batches that land during a slow read of the log's end share it, and one more read brings what it missed", async () => {
    const lines = [1, 2, 3].map((seq) => ({ seq, ts: seq, line: `step ${seq}` }));
    world["/api/deploys/d1/log"] = [lines[0]];
    const { client, shown } = await mount(() => useFetchDeployLog("d1"));
    await waitFor(() => expect(shown()).toHaveLength(1));
    holding = true;
    gets = [];

    world["/api/deploys/d1/log?after=1"] = [lines[1]];
    await frame("deploy.updated", { id: "d1", stack_id: "s1", status: "running" });
    world["/api/deploys/d1/log?after=1"] = [lines[1], lines[2]];
    for (let i = 0; i < 4; i++) await frame("deploy.updated", { id: "d1", stack_id: "s1", status: "running" });
    await deliver();

    await waitFor(() => expect(shown()).toEqual(lines));
    await waitFor(() => expect(client.isFetching()).toBe(0));
    expect(gets).toHaveLength(2);
  });
});

describe("a burst of frames", () => {
  const reviewReads = () => gets.filter((url) => url.startsWith("/api/auth/access-review")).length;
  const admitted = (count: number) => () => {
    for (let i = 0; i < count; i++) arrive("account.admitted", { account_id: `u${i}` });
  };

  test("reads each query it touches once, and once more for the frames that land during that read", async () => {
    world["/api/auth/access-review"] = { items: [], total: 0, stale_days: 90, has_more: false, next_offset: 0 };
    const { client, shown } = await mount(() => useFetchAccessReview(90));
    await waitFor(() => expect(shown()).toBeTruthy());
    gets = [];

    await followed(admitted(20));
    await waitFor(() => expect(client.isFetching()).toBe(0));
    expect(reviewReads()).toBe(1);

    holding = true;
    for (let i = 0; i < 5; i++) await followed(admitted(4));
    expect(reviewReads()).toBe(2);
    await deliver();
    await waitFor(() => expect(client.isFetching()).toBe(0));
    expect(reviewReads()).toBe(3);
  });

  test("still follows the other frames when one can't be followed", async () => {
    jest.spyOn(console, "warn").mockImplementation(() => undefined);
    world["/api/auth/access-review"] = { items: [], total: 0, stale_days: 90, has_more: false, next_offset: 0 };
    const { shown } = await mount(() => useFetchAccessReview(90));
    await waitFor(() => expect(shown()).toBeTruthy());
    gets = [];

    await followed(() => {
      arrive("chat.message.created", { message: null });
      arrive("account.admitted", { account_id: "u1" });
    });

    await waitFor(() => expect(reviewReads()).toBe(1));
  });
});

test("a foreground whose first tries for a socket fail reads again once one opens", async () => {
  jest.spyOn(Math, "random").mockReturnValue(0);
  world[rolePath] = { permissions: ["tickets:write"] };
  const { shown } = await mount(useRole);
  await waitFor(() => expect(shown()).toEqual({ permissions: ["tickets:write"] }));

  await act(async () => listeners.forEach((listener) => listener("background")));
  jest.mocked(api.post).mockRejectedValueOnce(new TypeError("Network request failed"));
  await act(async () => listeners.forEach((listener) => listener("active")));
  world[rolePath] = { permissions: [] };
  await socketCount(2);
  await openSocket();

  await waitFor(() => expect(shown()).toEqual({ permissions: [] }));
});
