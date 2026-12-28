import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { expect, it, vi } from "vitest";

import { StackBuildCard } from "@/components/stack/StackBuildCard";
import type { RailpackBuild, Stack } from "@/models/Stack";

const mocks = vi.hoisted(() => ({ get: vi.fn(async () => ({ data: [] })), patch: vi.fn() }));
vi.mock("@/api/client", () => ({ api: mocks, errorMessage: () => "" }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const stack = { id: "s-1", project_id: "p-1", name: "web", build_source: { repo_owner: "acme", repo_name: "web", branch: "main" } } as Stack;

it("keeps the command being typed when someone else changes the port, and has nothing left to save after a save", async () => {
  const client = new QueryClient();
  const card = (build: RailpackBuild) => (
    <QueryClientProvider client={client}>
      <StackBuildCard stack={stack} build={build} />
    </QueryClientProvider>
  );
  mocks.patch.mockResolvedValue({ data: stack });
  const user = userEvent.setup();
  const { rerender } = render(card({ port: 8080 }));
  await user.type(screen.getByLabelText(/^Build command/), "bun run build");

  rerender(card({ port: 3000 }));

  await waitFor(() => expect(screen.getByLabelText(/^Port/)).toHaveValue("3000"));
  expect(screen.getByLabelText(/^Build command/)).toHaveValue("bun run build");
  await user.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(mocks.patch).toHaveBeenCalledWith("/api/stacks/s-1", expect.objectContaining({ build_source: expect.objectContaining({ railpack: { build_command: "bun run build", port: 3000 } }) })));
  await waitFor(() => expect(screen.getByRole("button", { name: "Save" })).toBeDisabled());
});
