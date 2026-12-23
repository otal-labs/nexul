import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ContextAwareConfirmation } from "react-confirm";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { DeployStrategy } from "@nexul/client-core/deployStates";

import { StackVulnerabilitiesSection } from "@/components/stack/StackVulnerabilitiesSection";
import type { Stack } from "@/models/Stack";
import type { StackFinding, StackScan } from "@/models/StackScan";
import { useWorkspaceStore } from "@/stores/workspaceStore";

const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() }));

vi.mock("@/api/client", () => ({ api: mocks, errorMessage: () => "boom" }));

const stack: Stack = {
  id: "stack-1", project_id: "proj-1", name: "shop", slug: "shop", machine: "box", strategy: DeployStrategy.Compose, env: {}, managed: true,
  created_at: "2026-10-01T09:00:00Z", updated_at: "2026-10-01T09:00:00Z",
};

const finding: StackFinding = {
  finding_id: "f-1", image: "acme/web", id: "CVE-2026-0001", package: "openssl", installed: "3.0", fixed: "3.1", severity: "critical", first_seen_at: "2026-12-10T02:00:00Z",
};

const scan: StackScan = {
  enabled: true, running: false, scanned_at: "2026-12-10T02:00:00Z", list_built_at: "2026-12-09T06:00:00Z", images: [], open: { critical: 1 }, fixable: { critical: 1 }, accepted: 0,
  findings: { items: [finding], total: 1 },
};

const show = async (answer: StackScan) => {
  mocks.get.mockImplementation((url: string) => {
    if (url === "/api/stacks/stack-1/scan") return Promise.resolve({ data: answer });
    if (url === "/api/permissions/explain") return Promise.resolve({ data: { effective: [] } });
    if (url.includes("/plays")) return Promise.resolve({ data: [] });
    return Promise.resolve({ data: { role_name: "Member", permissions: [], projects: [{ project_id: "proj-1", actions: ["stacks:read", "stacks:write"] }] } });
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <ContextAwareConfirmation.ConfirmationRoot />
        <StackVulnerabilitiesSection stack={stack} />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  await waitFor(() => expect(client.isFetching()).toBe(0));
};

describe("StackVulnerabilitiesSection", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  });

  it("says that its scan waits behind another stack's, instead of offering to ask again", async () => {
    await show({ ...scan, waiting: true });
    expect(screen.getByText("Waiting to scan")).toBeInTheDocument();
    expect(screen.getByText("Another stack is scanned first")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Scan now" })).not.toBeInTheDocument();
  });

  it("never calls a stack clean whose scan failed or was made with an old list", async () => {
    const never: StackScan = { ...scan };
    delete never.scanned_at;
    await show({
      ...never, error: "the list of known vulnerabilities could not be downloaded", list_note: "no route to host",
      images: [{ image: "acme/db", ref: "acme/db:1", containers: ["db"], error: "it is too big" }],
      open: {}, fixable: {}, findings: { items: [], total: 0 },
    });
    expect(screen.getByText(/could not be downloaded/)).toBeInTheDocument();
    expect(screen.getByText("no route to host")).toBeInTheDocument();
    expect(screen.getByText("acme/db:1 was not scanned")).toBeInTheDocument();
    expect(screen.queryByText("None found.")).not.toBeInTheDocument();
  });

  it("says it is off and shows no list", async () => {
    await show({ ...scan, enabled: false, findings: { items: [], total: 0 } });
    expect(screen.getByText(/Image scans are off for this instance/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Scan now" })).not.toBeInTheDocument();
  });

  it("accepts a finding only with a reason", async () => {
    mocks.put.mockResolvedValue({ data: undefined });
    await show(scan);
    expect(screen.getByText("1 critical. 1 has a fix.")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: /CVE-2026-0001/ }));
    await userEvent.click(await screen.findByRole("button", { name: "Accept…" }));
    await userEvent.click(await screen.findByRole("button", { name: "Accept" }));
    expect(await screen.findByText("Say why the stack can live with it.")).toBeInTheDocument();
    expect(mocks.put).not.toHaveBeenCalled();
    await userEvent.type(screen.getByRole("textbox", { name: "Why" }), "Not reachable");
    await userEvent.click(screen.getByRole("button", { name: "Accept" }));
    await waitFor(() => expect(mocks.put).toHaveBeenCalledWith("/api/stacks/stack-1/findings/f-1/acceptance", { reason: "Not reachable" }));
  });
});
