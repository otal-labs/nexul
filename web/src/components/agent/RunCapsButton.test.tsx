import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { RunCapsButton } from "@/components/agent/RunCapsButton";
import { useWorkspaceStore } from "@/stores/workspaceStore";

const mocks = vi.hoisted(() => ({ get: vi.fn(), held: [] as string[] }));
vi.mock("@/api/client", () => ({ api: { get: mocks.get }, errorMessage: vi.fn() }));
vi.mock("@/hooks/WorkspaceHooks", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/hooks/WorkspaceHooks")>()),
  useHasPermission: (value: string) => mocks.held.includes(value),
}));

const renderButton = () =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <RunCapsButton />
    </QueryClientProvider>,
  );

beforeEach(() => {
  mocks.get.mockReset();
  mocks.get.mockResolvedValue({ data: { monthly_runs: 200, breaker_runs: 0, used_this_month: 12 } });
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

describe("RunCapsButton", () => {
  it("reads the caps for a viewer who holds autoplays:read", async () => {
    mocks.held = ["autoplays:read"];
    renderButton();
    await vi.waitFor(() => expect(mocks.get).toHaveBeenCalledWith("/api/plays/caps", { params: { workspace_id: "ws-1" } }));
  });

  it("asks nothing and shows no button for a viewer without it, whom the server refuses", () => {
    mocks.held = [];
    renderButton();
    expect(mocks.get).not.toHaveBeenCalled();
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });
});
