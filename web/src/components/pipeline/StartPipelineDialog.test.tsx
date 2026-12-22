import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";

import { StartPipelineDialog } from "@/components/pipeline/StartPipelineDialog";
import { renderWithClient } from "@/test/renderWithClient";

const mocks = vi.hoisted(() => ({ post: vi.fn() }));
vi.mock("@/api/client", () => ({ api: { post: mocks.post }, errorMessage: () => "it changed" }));

const pipeline = {
  id: "p-1",
  workspace_id: "ws-1",
  name: "Ship it",
  rev: 4,
  steps: [{ kind: "play" as const, name: "Plan" }, { kind: "gate" as const, name: "Look", role_id: "r-lead", role: "Lead" }, { kind: "play" as const, name: "Build" }],
  updated_by: "u-1",
  updated_at: "2026-12-22T10:00:00Z",
};

it("shows every step, whose computer it uses and who decides, and starts the list it showed", async () => {
  mocks.post.mockResolvedValue({ data: { run: null } });
  const onClose = vi.fn();
  renderWithClient(<StartPipelineDialog pipeline={pipeline} ticketId="t-1" onClose={onClose} />);
  const steps = within(screen.getByRole("list", { name: "Steps of Ship it" })).getAllByRole("listitem");
  expect(steps.map((s) => s.textContent)).toEqual(["1PlanRuns on your computer", "2LookWaits: Lead decides", "3BuildRuns on your computer"]);
  await userEvent.click(screen.getByRole("button", { name: "Start on my computer" }));
  expect(mocks.post).toHaveBeenCalledWith("/api/plays/pipeline-runs", { ticket_id: "t-1", pipeline_id: "p-1", rev: 4 });
  await vi.waitFor(() => expect(onClose).toHaveBeenCalled());
});

it("stays open when the server refuses a list that changed", async () => {
  mocks.post.mockRejectedValue(new Error("409"));
  const onClose = vi.fn();
  renderWithClient(<StartPipelineDialog pipeline={pipeline} ticketId="t-1" onClose={onClose} />);
  await userEvent.click(screen.getByRole("button", { name: "Start on my computer" }));
  await vi.waitFor(() => expect(screen.getByRole("button", { name: "Start on my computer" })).toBeEnabled());
  expect(onClose).not.toHaveBeenCalled();
});
