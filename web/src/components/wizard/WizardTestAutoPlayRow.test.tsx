import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { WizardTestAutoPlayRow } from "@/components/wizard/WizardTestAutoPlayRow";
import type { AutoPlay } from "@/models/AutoPlay";
import { useWorkspaceStore } from "@/stores/workspaceStore";

const mocks = vi.hoisted(() => ({ get: vi.fn(), patch: vi.fn() }));
vi.mock("@/api/client", () => ({ api: mocks, errorMessage: (error: unknown) => (error as Error).message }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const testing: AutoPlay = {
  id: "ap-test",
  play_id: "pl-test",
  workspace_id: "ws-1",
  enabled: false,
  moment: "ticket.entered_stage",
  moment_stage: "testing",
  schedule: null,
  conditions: { match: "all", groups: [{ match: "all", rules: [{ field: "tester", op: "unset", values: [] }] }] },
  priority: { rules: [], otherwise: "normal" },
  once_within_minutes: 0,
  run_on: "causer",
  run_as: "",
  memory_ids: [],
  one_at_a_time: false,
  resource: "",
  created_by: "",
  created_at: "",
  updated_at: "",
};

const serve = (permissions: string[]) =>
  mocks.get.mockImplementation(async (url: string) => {
    if (url === "/api/auth/me") return { data: { user: { id: "u-me" } } };
    if (url === "/api/workspaces/ws-1/me") return { data: { role_name: "Member", permissions } };
    if (url === "/api/workspaces/ws-1/plays") return { data: [{ id: "pl-test", label: "Test with AI", builtin_key: "test-with-ai", enabled: true, type: "ticket" }] };
    if (url === "/api/workspaces/ws-1/plays/pl-test/auto-plays") return { data: [{ ...testing, id: "ap-other", moment: "ticket.unblocked", moment_stage: null }, testing] };
    return { data: [] };
  });

const renderRow = () =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <WizardTestAutoPlayRow />
    </QueryClientProvider>,
  );

beforeEach(() => {
  mocks.get.mockReset();
  mocks.patch.mockReset();
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1", selectedProjectId: "" });
});

describe("WizardTestAutoPlayRow", () => {
  it("switches on the Testing auto play and keeps its conditions", async () => {
    serve(["plays:read", "autoplays:read", "autoplays:write"]);
    mocks.patch.mockResolvedValue({ data: { ...testing, enabled: true } });
    renderRow();

    const toggle = () => screen.getByRole("switch", { name: /Test tickets as they reach Testing/ });
    await waitFor(() => expect(toggle()).toBeEnabled());
    await userEvent.setup().click(toggle());

    await waitFor(() => expect(mocks.patch).toHaveBeenCalledOnce());
    const [url, body] = mocks.patch.mock.calls[0] as [string, Partial<AutoPlay>];
    expect(url).toBe("/api/workspaces/ws-1/plays/pl-test/auto-plays/ap-test");
    expect(body).toMatchObject({ enabled: true, conditions: testing.conditions, run_on: "causer" });
  });
});
