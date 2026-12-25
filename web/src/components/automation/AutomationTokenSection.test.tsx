import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ContextAwareConfirmation } from "react-confirm";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { AutomationTokenSection } from "@/components/automation/AutomationTokenSection";
import { AutomationKind } from "@/enums/Automation";
import type { Automation } from "@/models/Automation";

const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), del: vi.fn() }));

vi.mock("@/hooks/useActionState", async () => (await import("@/test/liveActions")).liveActions);
vi.mock("@/api/client", () => ({
  api: { get: mocks.get, post: mocks.post, delete: mocks.del },
  errorMessage: () => "error",
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const automation = (overrides: Partial<Automation> = {}): Automation => ({
  id: "a1",
  workspace_id: "ws-1",
  name: "Ticket finished",
  description: "",
  kind: AutomationKind.Custom,
  enabled: true,
  subscriptions: [],
  config_schema: {},
  config_values: {},
  scopes: ["tickets:write", "board:read"],
  token_prefix: "ab12",
  host_id: null,
  created_at: "2026-08-01T00:00:00Z",
  updated_at: "2026-08-01T00:00:00Z",
  ...overrides,
});

const renderSection = (a: Automation) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <ContextAwareConfirmation.ConfirmationRoot />
      <AutomationTokenSection automation={a} />
    </QueryClientProvider>,
  );
};

describe("AutomationTokenSection", () => {
  beforeEach(() => {
    mocks.get.mockReset();
    mocks.post.mockReset();
    mocks.del.mockReset();
    mocks.get.mockResolvedValue({ data: { instance_url: "https://demo.nexul.com" } });
  });

  it("reveals a fresh token after rotating", async () => {
    mocks.post.mockResolvedValue({ data: { automation: automation(), token: "dep_new_token" } });
    const user = userEvent.setup();
    renderSection(automation());

    await user.click(screen.getByRole("button", { name: "Rotate" }));
    await user.click(await screen.findByRole("button", { name: "Rotate token" }));

    expect(await screen.findByText("dep_new_token")).toBeInTheDocument();
    expect(mocks.post).toHaveBeenCalledWith("/api/automations/a1/token");
  });

  it("says an older token's scopes still do what they did, and lists only the scopes", async () => {
    renderSection(automation({ scopes: ["workspaces:write", "as_before:0599"] }));
    expect(await screen.findByText(/^Made before an update/)).toBeInTheDocument();
    expect(screen.getAllByRole("listitem")).toHaveLength(1);
  });

  it("revokes the token once confirmed", async () => {
    mocks.del.mockResolvedValue({ data: automation({ token_revoked_at: "2026-08-03T00:00:00Z" }) });
    const user = userEvent.setup();
    renderSection(automation());

    await user.click(screen.getByRole("button", { name: "Revoke" }));
    await user.click(await screen.findByRole("button", { name: "Revoke token" }));

    expect(mocks.del).toHaveBeenCalledWith("/api/automations/a1/token");
  });
});
