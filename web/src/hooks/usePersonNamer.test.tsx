import { QueryClientProvider } from "@tanstack/react-query";
import { renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, expect, it, vi } from "vitest";

import { useActorNamer } from "@/hooks/usePersonNamer";
import { queryClient } from "@/lib/queryClient";
import { useSessionStore } from "@/stores/sessionStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";

const mocks = vi.hoisted(() => ({ get: vi.fn(), permissions: [] as string[] }));
vi.mock("@/api/client", () => ({ api: { get: mocks.get }, errorMessage: () => "boom" }));

const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>;
const asked = () => mocks.get.mock.calls.map(([url]) => url as string);

beforeEach(() => {
  queryClient.clear();
  mocks.get.mockReset().mockImplementation((url: string) => {
    if (url === "/api/team") return Promise.resolve({ data: { people: [{ id: "u-2", login: "bob", display_name: "Bob Team" }] } });
    if (url === "/api/workspaces/ws-1/people") return Promise.resolve({ data: { people: [{ user_id: "u-2", login: "bob", display_name: "Bob" }] } });
    return Promise.resolve({ data: { user: { id: "u-1" }, instance_permissions: mocks.permissions } });
  });
  useSessionStore.setState({ token: "t", isLoggedIn: true });
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

it("names a colleague from the workspace's people, without asking for the team the server would refuse", async () => {
  mocks.permissions = ["tickets:read"];
  const { result } = renderHook(() => useActorNamer(), { wrapper });
  await waitFor(() => expect(result.current("u-2:mcp")).toBe("Bob via MCP"));
  expect(result.current("u-9")).toBe("u-9");
  expect(asked()).not.toContain("/api/team");
});

it("names anyone from the team for a viewer who may see it, and asks for nothing else", async () => {
  mocks.permissions = ["accounts:read"];
  const { result } = renderHook(() => useActorNamer(), { wrapper });
  await waitFor(() => expect(result.current("u-2")).toBe("Bob Team"));
  expect(asked().filter((url) => url.includes("/people"))).toEqual([]);
});
