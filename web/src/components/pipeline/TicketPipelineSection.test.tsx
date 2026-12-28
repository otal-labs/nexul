import { act, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { expect, it, vi } from "vitest";

import { TicketPipelineSection } from "@/components/pipeline/TicketPipelineSection";
import type { Ticket } from "@/models/Ticket";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { renderWithClient, testClient } from "@/test/renderWithClient";

const mocks = vi.hoisted(() => ({ get: vi.fn() }));
vi.mock("@/api/client", () => ({ api: { get: mocks.get }, errorMessage: () => "error" }));
vi.mock("@/hooks/AuthHooks", () => ({ useFetchMe: () => ({ data: { user: { id: "u-1" } } }) }));
vi.mock("@/hooks/useActionState", async () => (await import("@/test/liveActions")).liveActions);
vi.mock("@/hooks/AccessHooks", () => ({ useAreaAccess: () => () => true, useSeesTeam: () => false }));

const pipeline = { id: "p-1", workspace_id: "ws-1", name: "Ship it", rev: 1, steps: [{ kind: "play", name: "Plan" }], updated_by: "u-1", updated_at: "2026-12-22T10:00:00Z" };
const run = (state: string) => ({
  id: "r-1", ticket_id: "t-1", pipeline_id: "p-1", name: "Ship it", person_id: "u-2", state, step: 0, steps: pipeline.steps, log: [], rev: 1,
  started_at: "2026-12-22T10:00:00Z", can_decide: false,
});

it("a start left open when a teammate starts a pipeline does not come back by itself when that one ends", async () => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1", selectedWorkspaceSlug: "acme" });
  let current: object | null = null;
  mocks.get.mockImplementation(async (url: string) => ({ data: url.includes("pipeline-runs") ? { run: current } : url.includes("pipelines") ? { pipelines: [pipeline] } : [] }));
  const client = testClient();
  renderWithClient(
    <MemoryRouter>
      <TicketPipelineSection ticket={{ id: "t-1", project_id: "pr-1" } as Ticket} />
    </MemoryRouter>,
    client,
  );
  await userEvent.click(await screen.findByRole("button", { name: "Start a pipeline" }));
  await userEvent.click(await screen.findByRole("menuitem", { name: "Ship it" }));
  expect(await screen.findByRole("dialog")).toBeInTheDocument();

  current = run("running");
  await act(() => client.invalidateQueries());
  await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  current = run("done");
  await act(() => client.invalidateQueries());

  expect(await screen.findByRole("button", { name: "Start a pipeline" })).toBeInTheDocument();
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
});
