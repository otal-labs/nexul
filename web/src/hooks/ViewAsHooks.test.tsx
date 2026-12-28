import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { InternalAxiosRequestConfig } from "axios";
import type { ReactNode } from "react";
import { MemoryRouter, useLocation } from "react-router";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { api } from "@/api/client";
import { useLogout } from "@/hooks/AuthHooks";
import { useSaveTopology } from "@/hooks/TopologyHooks";
import { useStartViewAs } from "@/hooks/ViewAsHooks";
import { useFlowStore } from "@/stores/flowStore";
import { useSessionStore } from "@/stores/sessionStore";
import { useViewAsStore } from "@/stores/viewAsStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";

const alice = { workspaceId: "ws-1", workspaceName: "Acme", userId: "u-alice", name: "Alice", avatarUrl: "" };

const sent: InternalAxiosRequestConfig[] = [];
const realAdapter = api.defaults.adapter ?? [];

const answer = (config: InternalAxiosRequestConfig) => {
  sent.push(config);
  const data = config.url === "/api/workspaces" ? [{ id: "ws-1", slug: "acme", name: "Acme" }] : { workspace_id: "ws-1", user_id: "u-alice", name: "Alice", avatar_url: "" };
  return Promise.resolve({ data, status: 200, statusText: "OK", headers: {}, config });
};

const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
const wrapper = ({ children }: { children: ReactNode }) => (
  <QueryClientProvider client={client}>
    <MemoryRouter initialEntries={["/settings/team"]}>{children}</MemoryRouter>
  </QueryClientProvider>
);

describe("view as hooks", () => {
  beforeEach(() => {
    sent.length = 0;
    client.clear();
    api.defaults.adapter = answer;
    useSessionStore.getState().login("tok-1");
    useViewAsStore.getState().exit();
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-9", selectedWorkspaceSlug: "other" });
  });

  afterEach(() => {
    api.defaults.adapter = realAdapter;
  });

  it("starts a view: records the target and the page it started from, selects its workspace, drops the viewer's cached reads and opens the workspace home", async () => {
    client.setQueryData(["getTeam"], { people: [] });
    const { result } = renderHook(() => ({ start: useStartViewAs(), at: useLocation().pathname }), { wrapper });
    await waitFor(() => expect(sent.some((c) => c.url === "/api/workspaces")).toBe(true));

    await act(() => result.current.start.mutateAsync({ workspaceId: "ws-1", workspaceName: "Acme", userId: "u-alice" }));

    expect(sent.find((c) => c.method === "post")?.url).toBe("/api/workspaces/ws-1/members/u-alice/view-as");
    expect(useViewAsStore.getState().target).toEqual({ ...alice, returnTo: "/settings/team" });
    expect(useWorkspaceStore.getState()).toMatchObject({ selectedWorkspaceId: "ws-1", selectedWorkspaceSlug: "acme" });
    expect(client.getQueryData(["getTeam"])).toBeUndefined();
    expect(result.current.at).toBe("/acme");
  });

  it.each([
    ["signing out", "/api/auth/sessions/current"],
    ["starting a view", ""],
  ])("saves a drawing that still waits before %s, as the person who drew it", async (_, then) => {
    const held: (() => void)[] = [];
    api.defaults.adapter = async (config: InternalAxiosRequestConfig) => {
      if (config.method !== "put") return answer(config);
      sent.push(config);
      await new Promise<void>((resolve) => held.push(resolve));
      return { data: { schema_version: 2, nodes: [], edges: [] }, status: 200, statusText: "OK", headers: {}, config };
    };
    useFlowStore.setState({ workspaceId: "ws-1" });
    const { result } = renderHook(() => ({ save: useSaveTopology(), out: useLogout(), view: useStartViewAs() }), { wrapper });
    const tick = () => act(async () => {
      for (let turn = 0; turn < 10; turn++) await new Promise((resolve) => setTimeout(resolve, 0));
    });
    result.current.save.mutate();
    await tick();
    result.current.save.mutate();
    if (then) result.current.out.mutate();
    if (!then) result.current.view.mutate({ workspaceId: "ws-1", workspaceName: "Acme", userId: "u-alice" });
    await tick();
    expect(sent.some((c) => c.url === "/api/auth/sessions/current")).toBe(false);
    expect(useViewAsStore.getState().target).toBeNull();
    while (held.length) {
      held.shift()!();
      await tick();
    }
    const puts = sent.filter((c) => c.method === "put");
    expect(puts.map((c) => [c.headers.Authorization, c.headers.has("X-View-As-User")])).toEqual([["Bearer tok-1", false], ["Bearer tok-1", false]]);
    if (then) expect(sent.findIndex((c) => c.url === then)).toBeGreaterThan(sent.indexOf(puts[1]!));
    if (!then) expect(useViewAsStore.getState().target?.userId).toBe("u-alice");
  });

  it("signs out as the viewer, not as the person being viewed", async () => {
    useViewAsStore.getState().start(alice);
    const { result } = renderHook(() => useLogout(), { wrapper });

    await act(() => result.current.mutateAsync());

    const request = sent.find((c) => c.method === "delete");
    expect(request?.url).toBe("/api/auth/sessions/current");
    expect(request?.headers.has("X-View-As-User")).toBe(false);
    expect(useViewAsStore.getState().target).toBeNull();
    expect(useSessionStore.getState().isLoggedIn).toBe(false);
  });
});
