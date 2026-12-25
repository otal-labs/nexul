import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { ContextAwareConfirmation } from "react-confirm";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { StackDangerZoneSection } from "@/components/stack/StackDangerZoneSection";
import { asOwner } from "@/test/viewer";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { keptRecordsClause } from "@/models/DNS";
import type { StackWithBranches } from "@/models/Stack";
import { renderWithClient } from "@/test/renderWithClient";
import { makeStack } from "@/test/makeStack";

const mocks = vi.hoisted(() => ({ get: vi.fn(), _delete: vi.fn() }));

vi.mock("@/api/client", () => ({
  api: { get: mocks.get, delete: mocks._delete },
  errorMessage: () => "boom",
}));

const stack: StackWithBranches = makeStack({ name: "edge", slug: "edge", strategy: "run", managed: true });

const openConfirm = async (s: StackWithBranches, keptRecords = "") => {
  const user = userEvent.setup();
  renderWithClient(
    <MemoryRouter>
      <ContextAwareConfirmation.ConfirmationRoot />
      <StackDangerZoneSection stack={s} projectPath="/p" hostnames={[]} keptRecords={keptRecords} />
    </MemoryRouter>,
  );
  await user.click(await screen.findByRole("button", { name: "Delete stack" }));
  return within(await screen.findByRole("dialog"));
};

describe("StackDangerZoneSection delete confirm", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
    mocks.get.mockImplementation(asOwner());
  });

  it("promises a managed stack's containers are removed by its runner", async () => {
    const dialog = await openConfirm(stack);
    expect(dialog.getByText(/runner removes its containers, once it is online if it is not now/)).toBeInTheDocument();
    await userEvent.click(dialog.getByRole("button", { name: "Cancel" }));
  });

  it("says an adopted stack's containers keep running", async () => {
    const dialog = await openConfirm({ ...stack, managed: false });
    expect(dialog.getByText(/containers keep running, because they were started outside Nexul/)).toBeInTheDocument();
    expect(dialog.queryByText(/removes its containers/)).not.toBeInTheDocument();
    await userEvent.click(dialog.getByRole("button", { name: "Cancel" }));
  });

  it("names the DNS records that stay", async () => {
    const exposure = { id: "e1", gateway_id: "g1", service: "web", port: 80, zone_id: "z1", zone: "example.com", created_at: "", updated_at: "" };
    const exposures = [
      { ...exposure, hostname: "own.example.com", record_adopted: true },
      { ...exposure, hostname: "made.example.com" },
      { ...exposure, hostname: "other-stack.example.com", record_adopted: true },
    ];
    const dialog = await openConfirm(stack, keptRecordsClause(exposures, ["own.example.com", "made.example.com"]));
    expect(dialog.getByText(/The DNS record of own\.example\.com was there before Nexul and stays\./)).toBeInTheDocument();
    await userEvent.click(dialog.getByRole("button", { name: "Cancel" }));
  });

  it("names the branch copies that go with the stack", async () => {
    const copy = { ...makeStack({ id: "copy-1", name: "edge-feature-x" }), derived_from: stack.id };
    const dialog = await openConfirm({ ...stack, branch_deployments: [copy] });
    expect(dialog.getByText(/Its branch copies go with it: edge-feature-x\./)).toBeInTheDocument();
    await userEvent.click(dialog.getByRole("button", { name: "Cancel" }));
  });
});
