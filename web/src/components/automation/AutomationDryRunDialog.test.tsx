import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { AutomationDryRunDialog } from "@/components/automation/AutomationDryRunDialog";
import type { AutomationDryRun } from "@/models/AutomationDryRun";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { renderWithClient } from "@/test/renderWithClient";
import { asOwner } from "@/test/viewer";

const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));
vi.mock("@/api/client", () => ({ api: { get: mocks.get, post: mocks.post }, errorMessage: (e: Error) => e.message }));

const active = { id: "v1", sequence: 1, status: "active" };
const pending = { id: "v2", sequence: 2, status: "pending" };
const event = { id: "e1", topic: "ticket.created", subject: "STO-1 Fix the cart", created_at: new Date().toISOString() };

const serve = (versions: object, events: object) =>
  mocks.get.mockImplementation(asOwner((url) => (url.endsWith("/versions/diff") ? versions : events)));

const answer: AutomationDryRun = {
  outcome: "failure",
  returned: "undefined",
  duration_ms: 12,
  logs: "",
  truncated: false,
  warning: "",
  calls: [
    { kind: "api", method: "GET", target: "/api/tickets/1", status: 200, made_up: false },
    { kind: "api", method: "PATCH", target: "/api/tickets/1/status", body: '{"status":"done"}', status: 200, made_up: true, out_of_scope: true },
    { kind: "program", method: "child_process.exec", target: "curl example.com", made_up: true },
  ],
};

const openDialog = async () => {
  renderWithClient(<AutomationDryRunDialog automationId="a1" />);
  await userEvent.click(await screen.findByRole("button", { name: "Dry run" }));
};

describe("AutomationDryRunDialog", () => {
  beforeEach(() => {
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
    mocks.get.mockReset();
    mocks.post.mockReset();
  });

  it("offers nothing to run before any code was pushed", async () => {
    serve({ active: null, pending: null }, { topics: [], events: [] });
    await openDialog();

    expect(await screen.findByText("No code was pushed to this automation yet.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Run" })).toBeDisabled();
  });

  it("runs the version and event picked, and says of each call whether it was made", async () => {
    serve({ active, pending }, { topics: ["ticket.created"], events: [event] });
    mocks.post.mockResolvedValue({ data: answer });
    await openDialog();
    await userEvent.click(await screen.findByRole("combobox", { name: "Version" }));
    await userEvent.click(screen.getByRole("option", { name: "#2 pending" }));
    await userEvent.click(await screen.findByRole("combobox", { name: "Event" }));
    expect(screen.getByRole("option", { name: /STO-1 Fix the cart/ })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("option", { name: "Sample ticket.created" }));
    expect(screen.getByText(/Not a full lock/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Run" }));

    const calls = within(await screen.findByRole("region", { name: "Calls" })).getAllByRole("listitem");
    expect(mocks.post).toHaveBeenCalledWith("/api/automations/a1/dry-run", { version_id: "v2", topic: "ticket.created" }, expect.anything());
    expect(calls.map((c) => c.textContent)).toEqual([
      expect.stringContaining("Read, 200"),
      expect.stringContaining("A real run is refused here"),
      expect.stringContaining("Not made, and the code got an error"),
    ]);
  });
});
