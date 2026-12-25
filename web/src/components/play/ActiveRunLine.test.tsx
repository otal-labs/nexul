import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { ActiveRunLine } from "@/components/play/ActiveRunLine";
import { makeTrail } from "@/test/makeTrail";
import { useWorkspaceStore } from "@/stores/workspaceStore";

vi.mock("@/api/client", () => ({ api: { get: vi.fn() }, errorMessage: String }));

it("names a starter who has left the workspace in words, never by id", async () => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  vi.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/plays/runs") return { data: [makeTrail({ state: "running", ended_at: null, starter_id: "u-gone" })] };
    if (url === "/api/workspaces/ws-1/people") return { data: { people: [] } };
    return { data: [] };
  });
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <ActiveRunLine targetType="ticket" targetId="t-1" />
    </QueryClientProvider>,
  );

  expect(await screen.findByText(/Run started by a former member/)).toBeInTheDocument();
});
