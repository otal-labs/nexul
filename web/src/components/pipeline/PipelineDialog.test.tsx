import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { expect, it, vi } from "vitest";

import type { Pipeline } from "@nexul/client-core/pipelines";

import { PipelineDialog } from "@/components/pipeline/PipelineDialog";

vi.mock("@/hooks/useActionState", async () => (await import("@/test/liveActions")).liveActions);

const mocks = vi.hoisted(() => ({ get: vi.fn(async () => ({ data: [] })), put: vi.fn() }));
vi.mock("@/api/client", () => ({ api: mocks, errorMessage: () => "" }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const gate = (name: string) => ({ kind: "gate" as const, name, role_id: "" });

it("saves the step taken out and the name someone else gave it meanwhile", async () => {
  const pipeline = { id: "pl-1", workspace_id: "ws-1", name: "Ship", steps: [gate("Design"), gate("Review")] } as Pipeline;
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const dialog = (now: Pipeline) => (
    <QueryClientProvider client={client}>
      <PipelineDialog workspaceId="ws-1" pipeline={now} onClose={() => {}} />
    </QueryClientProvider>
  );
  mocks.put.mockResolvedValue({ data: pipeline });
  const user = userEvent.setup();
  const { rerender } = render(dialog(pipeline));

  await user.click(within(screen.getAllByRole("listitem")[0]!).getByRole("button", { name: /remove/i }));
  rerender(dialog({ ...pipeline, name: "Ship it" }));

  expect(screen.getAllByRole("listitem")).toHaveLength(1);
  await user.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(mocks.put).toHaveBeenCalledWith("/api/plays/pipelines/pl-1", { workspace_id: "ws-1", name: "Ship it", steps: [gate("Review")] }));
});
