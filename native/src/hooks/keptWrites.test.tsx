import { QueryClientProvider, notifyManager } from "@tanstack/react-query";
import { act, renderHook } from "@testing-library/react-native";
import type { ReactNode } from "react";
import { AppState } from "react-native";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { useFetchMessages, usePostMessage } from "@/hooks/ChatHooks";
import { meQuery } from "@/hooks/AuthHooks";
import { useFetchShippedDigest, useSetShippedDigest } from "@/hooks/ShippedHooks";
import { useFetchStack, useFetchStacks } from "@/hooks/StackHooks";
import { useUpdateTicketStatus } from "@/hooks/TicketChangeHooks";
import { useFetchTicketsByProject } from "@/hooks/TicketHooks";
import { dispatch } from "@/hooks/useLiveEvents";
import { myRoleQuery, useFetchMyRole, workspacesQuery } from "@/hooks/WorkspaceHooks";
import { queryClient } from "@/lib/queryClient";
import { emptyPhone, keptRows } from "@/lib/sqliteFake";
import { useSessionStore } from "@/stores/sessionStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("expo-sqlite", () => jest.requireActual<typeof import("@/lib/sqliteFake")>("@/lib/sqliteFake").sqliteFake);
jest.mock("expo-secure-store", () => ({ getItem: () => null, setItem: jest.fn(), deleteItemAsync: jest.fn(() => Promise.resolve()) }));
jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn(), patch: jest.fn(), put: jest.fn() } }));

// Query notifications otherwise land on a zero timeout after act has returned.
notifyManager.setScheduler((callback) => callback());

// The listener the store added when the query client loaded, before any test.
const listeners = jest.mocked(AppState.addEventListener).mock.calls.map(([, change]) => change);
const background = () => listeners.forEach((change) => change("background"));

const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>;

const message = (id: string, body: string) => ({
  id, conversation_id: "c1", author_id: "alice", author_kind: "user" as const, body, mentions: null, created_at: `2026-12-30T10:00:0${id.slice(1)}Z`, updated_at: "2026-12-30T10:00:00Z",
});
const ticket = (status: string) => ({
  id: "t-1", project_id: "p-1", type_id: "", title: "Ship it", body: "", status, position: 0, number: 1, developer: "", tester: "", labels: null, created_at: "2026-12-30T10:00:00Z", updated_at: "2026-12-30T10:00:00Z",
});

// What a restart right now would show for the key, after the app wrote what it had.
const kept = <T,>(key: string): T | undefined => {
  background();
  const row = keptRows().find(({ hash }) => hash.startsWith(`["${key}"`));
  return row && (JSON.parse(row.json) as T);
};

const deferred = <T,>() => {
  let resolve: (value: T) => void = () => undefined;
  let reject: (error: Error) => void = () => undefined;
  const promise = new Promise<T>((yes, no) => {
    resolve = yes;
    reject = no;
  });
  return { promise, resolve, reject };
};

beforeEach(() => {
  emptyPhone();
  useSessionStore.getState().signIn("https://nexul.example.com", "ses_alice");
});

afterEach(() => useSessionStore.getState().signOut());
afterAll(emptyPhone);

test("a message still being sent is not kept, and it is once the server has it", async () => {
  queryClient.setQueryData(["getMe"], { user: { id: "alice" } });
  jest.mocked(api.get).mockResolvedValue([message("m1", "hello")]);
  const { promise, resolve } = deferred<unknown>();
  jest.mocked(api.post).mockReturnValue(promise);
  const { result } = await renderHook(() => ({ messages: useFetchMessages("c1"), post: usePostMessage("c1") }), { wrapper });
  await act(async () => undefined);

  await act(async () => result.current.post.mutate({ body: "on my way" }));
  expect(result.current.messages.data?.map((m) => m.body)).toEqual(["hello", "on my way"]);
  expect(kept("getChatMessages")).toEqual([message("m1", "hello")]);

  // Another one still on its way when this one is confirmed.
  await act(async () => void queryClient.setQueryData(["getChatMessages", "c1"], [message("m1", "hello"), { ...message("m3", "still going"), pending: true }]));
  await act(async () => resolve(message("m2", "on my way")));
  expect(kept("getChatMessages")).toEqual([message("m1", "hello"), message("m2", "on my way")]);
});

test("a ticket's move is not kept while it is out, nor after a refusal nobody could read the board after", async () => {
  jest.mocked(api.get).mockResolvedValueOnce([ticket("todo")]);
  const { promise, reject } = deferred<unknown>();
  jest.mocked(api.patch).mockReturnValue(promise);
  const { result } = await renderHook(() => ({ tickets: useFetchTicketsByProject("p-1"), move: useUpdateTicketStatus() }), { wrapper });
  await act(async () => undefined);
  jest.mocked(api.get).mockRejectedValue(new ApiError(400, null, "failed"));

  await act(async () => result.current.move.mutate({ id: "t-1", status: "done" }));
  expect(result.current.tickets.data?.[0]?.status).toBe("done");
  expect(kept<{ status: string }[]>("getTicketsByProject")?.[0]?.status).toBe("todo");

  await act(async () => reject(new ApiError(403, null, "refused")));
  // A frame for the same list lands on top of the move the server refused.
  await act(async () => void queryClient.setQueriesData<{ id: string }[]>({ queryKey: ["getTicketsByProject"] }, (list) => list && [...list, { ...ticket("todo"), id: "t-2" }]));
  expect(kept<{ status: string }[]>("getTicketsByProject")?.[0]?.status).toBe("todo");
});

test("a switch that shows before the server answers is kept only as it answered", async () => {
  jest.mocked(api.get).mockResolvedValue({ on: false });
  const { promise, resolve } = deferred<unknown>();
  jest.mocked(api.put).mockReturnValue(promise);
  const { result } = await renderHook(() => ({ digest: useFetchShippedDigest(), set: useSetShippedDigest() }), { wrapper });
  await act(async () => undefined);

  await act(async () => result.current.set.mutate(true));
  expect(result.current.digest.data).toEqual({ on: true });
  expect(kept("getShippedDigest")).toEqual({ on: false });

  await act(async () => resolve({ on: true }));
  expect(kept("getShippedDigest")).toEqual({ on: true });
});

test("signing out takes every kept answer off the disk, and so does signing in", async () => {
  jest.mocked(api.get).mockResolvedValue([ticket("todo")]);
  await renderHook(() => useFetchTicketsByProject("p-1"), { wrapper });
  await act(async () => undefined);
  background();
  expect(keptRows()).toHaveLength(1);

  await act(async () => useSessionStore.getState().signOut());
  expect(keptRows()).toEqual([]);

  await act(async () => useSessionStore.getState().signIn("https://nexul.example.com", "ses_alice"));
  await renderHook(() => useFetchTicketsByProject("p-1"), { wrapper });
  await act(async () => undefined);
  background();
  expect(keptRows()).toHaveLength(1);
  await act(async () => useSessionStore.getState().signIn("https://nexul.example.com", "ses_bob"));
  expect(keptRows()).toEqual([]);
});

test("a change the last account had out is not written as the next account's", async () => {
  jest.mocked(api.get).mockResolvedValue([ticket("todo")]);
  jest.mocked(api.patch).mockReturnValue(new Promise(() => undefined));
  const first = await renderHook(() => ({ tickets: useFetchTicketsByProject("p-1"), move: useUpdateTicketStatus() }), { wrapper });
  await act(async () => undefined);
  await act(async () => first.result.current.move.mutate({ id: "t-1", status: "done" }));
  await first.unmount();

  await act(async () => useSessionStore.getState().signOut());
  await act(async () => useSessionStore.getState().signIn("https://nexul.example.com", "ses_bob"));
  jest.mocked(api.get).mockResolvedValue({ on: false });
  jest.mocked(api.put).mockResolvedValue({ on: true });
  const next = await renderHook(() => ({ digest: useFetchShippedDigest(), set: useSetShippedDigest() }), { wrapper });
  await act(async () => undefined);
  await act(async () => next.result.current.set.mutate(true));
  background();

  expect(keptRows().map((row) => row.hash)).toEqual(['["getShippedDigest"]']);
});

const role = (permissions: string[], projects: { project_id: string; actions: string[] }[]) => ({ role_name: "Member", roles: [{ id: "r-1", name: "Member", is_owner: false }], permissions, projects });
const removed = { topic: "access.grant.changed", type: "event", payload: { resource_type: "project", resource_id: "p-1", target: "user", user_id: "alice", role_id: "" } };
const taskList = ["getTicketsByProject", "p-1"];

// A project taken away: what was kept of it would be on screen again at the next launch.
describe("a change to the viewer's own access takes every kept answer off the disk", () => {
  beforeEach(() => queryClient.setQueryData(["getMe"], { user: { id: "alice" } }));

  const readTickets = async () => {
    jest.mocked(api.get).mockResolvedValue([ticket("todo")]);
    const screen = await renderHook(() => useFetchTicketsByProject("p-1"), { wrapper });
    await act(async () => undefined);
    background();
    expect(keptRows().map(({ hash }) => hash)).toContain(JSON.stringify(taskList));
    return screen;
  };

  test("and no frame writes a list nobody has open back", async () => {
    await (await readTickets()).unmount();

    await act(async () => dispatch(queryClient)(removed));
    expect(queryClient.getQueryData(taskList)).toBeUndefined();
    await act(async () => void queryClient.setQueriesData<unknown[]>({ queryKey: taskList }, (list) => list && [...list, ticket("late")]));
    background();

    expect(keptRows()).toEqual([]);
  });

  test("nor a frame on a list that is open and hasn't been read since", async () => {
    await readTickets();
    jest.mocked(api.get).mockReturnValue(new Promise(() => undefined));

    await act(async () => dispatch(queryClient)(removed));
    await act(async () => void queryClient.setQueriesData<unknown[]>({ queryKey: taskList }, (list) => list && [...list, ticket("late")]));
    background();

    expect(keptRows()).toEqual([]);
  });

  test("nor a move that was out and is saved after it", async () => {
    await readTickets();
    const { promise, resolve } = deferred<unknown>();
    jest.mocked(api.patch).mockReturnValue(promise);
    const { result } = await renderHook(() => useUpdateTicketStatus(), { wrapper });
    await act(async () => result.current.mutate({ id: "t-1", status: "done" }));
    jest.mocked(api.get).mockReturnValue(new Promise(() => undefined));

    await act(async () => dispatch(queryClient)(removed));
    await act(async () => resolve(ticket("done")));
    background();

    expect(keptRows()).toEqual([]);
  });

  test("nor a read that was asked before it and answers after", async () => {
    const { promise, resolve } = deferred<unknown>();
    jest.mocked(api.get).mockReturnValue(promise);
    await renderHook(() => useFetchTicketsByProject("p-1"), { wrapper });

    // The first load is joined by the refetch the frame asks for, so this answer is from before the change.
    await act(async () => dispatch(queryClient)(removed));
    await act(async () => resolve([ticket("todo")]));
    background();

    expect(keptRows()).toEqual([]);
  });

  const both = [{ project_id: "p-1", actions: ["tickets:read"] }, { project_id: "p-2", actions: ["tickets:read"] }];
  test.each([
    ["the role loses a permission", () => myRoleQuery.options("ws-1"), role(["tickets:read", "docs:read"], []), role(["tickets:read"], [])],
    ["a project is taken away", () => myRoleQuery.options("ws-1"), role([], both), role([], both.slice(1))],
    ["a project's actions shrink", () => myRoleQuery.options("ws-1"), role([], both), role([], [{ project_id: "p-1", actions: [] }, ...both.slice(1)])],
    ["an instance permission goes", () => meQuery.options(), { user: { id: "alice" }, instance_permissions: ["dns:read"] }, { user: { id: "alice" }, instance_permissions: [] }],
    ["the instance has another owner", () => meQuery.options(), { user: { id: "alice" }, instance_owner: true }, { user: { id: "alice" }, instance_owner: false }],
    ["a workspace is gone", () => workspacesQuery.options(), [{ id: "ws-1" }, { id: "ws-2" }], [{ id: "ws-1" }]],
  ])("also when no frame said so and the server's next answer grants less: %s", async (_name, options, before, after) => {
    const query = options() as ReturnType<typeof meQuery.options>;
    jest.mocked(api.get).mockResolvedValue(before);
    await act(async () => void (await queryClient.fetchQuery({ ...query, staleTime: 0 })));
    await (await readTickets()).unmount();

    // The same answer again takes nothing away.
    jest.mocked(api.get).mockResolvedValue(structuredClone(before));
    await act(async () => void (await queryClient.fetchQuery({ ...query, staleTime: 0 })));
    background();
    expect(keptRows().some(({ hash }) => hash.includes("getTicketsByProject"))).toBe(true);

    jest.mocked(api.get).mockResolvedValue(after);
    await act(async () => void (await queryClient.fetchQuery({ ...query, staleTime: 0 })));
    background();

    expect(keptRows().map(({ hash }) => hash)).toEqual([JSON.stringify(query.queryKey)]);
  });

  test("and a role frame that narrows what the viewer holds does the same", async () => {
    let mine = role(["tickets:read", "docs:read"], []);
    const answers: Record<string, () => unknown> = { "/api/workspaces": () => [{ id: "ws-1" }], "/api/workspaces/ws-1/me": () => mine };
    jest.mocked(api.get).mockImplementation(async (path: string) => answers[path]?.() ?? [ticket("todo")]);
    await renderHook(() => useFetchMyRole("ws-1"), { wrapper });
    const tickets = await renderHook(() => useFetchTicketsByProject("p-1"), { wrapper });
    await act(async () => undefined);
    background();
    expect(keptRows().map(({ hash }) => hash)).toContain(JSON.stringify(taskList));
    await tickets.unmount();
    mine = role(["docs:read"], []);

    await act(async () => dispatch(queryClient)({ topic: "role.updated", type: "event", payload: { workspace_id: "ws-1", role_id: "r-1" } }));
    await act(async () => undefined);
    background();

    expect(keptRows().map(({ hash }) => hash)).toEqual(['["getMyRole","ws-1"]', '["getWorkspaces"]']);
  });
});

test("a stack's variables reach neither the cache nor the disk", async () => {
  const stack = {
    id: "s-1", project_id: "p-1", name: "api", slug: "api", machine: "box-1", strategy: "run", managed: true, created_at: "", updated_at: "",
    env: { DATABASE_URL: "postgres://acme:hunter2@db" },
    branch_deploy_rules: [{ pattern: "*", overrides: { API_KEY: "hunter2" } }],
    branch_deployments: [{ id: "s-2", env: { DATABASE_URL: "postgres://acme:hunter2@db" } }],
    command: ["tunnel", "run", "--token", "hunter2"],
  };
  queryClient.setQueryData(["getWorkspaces"], [{ id: "ws-1", name: "Acme" }]);
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  jest.mocked(api.get).mockImplementation((path: string) => Promise.resolve(path.startsWith("/api/stacks?") ? [stack] : stack));
  await renderHook(() => [useFetchStacks(), useFetchStack("s-1")], { wrapper });
  await act(async () => undefined);

  expect(JSON.stringify(queryClient.getQueriesData({ predicate: ({ queryKey }) => String(queryKey[0]).startsWith("getStack") }))).not.toContain("hunter2");
  expect(kept<{ name: string }>("getStack")?.name).toBe("api");
  expect(kept<{ name: string }[]>("getStacks")?.[0]?.name).toBe("api");
  expect(JSON.stringify(keptRows())).not.toContain("hunter2");
});
