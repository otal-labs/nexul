import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { toast } from "sonner";
import { expect, it, vi } from "vitest";

import type { GitHost } from "@nexul/client-core/gitHosts";

import { api } from "@/api/client";
import { GitHostRow } from "@/components/githosts/GitHostRow";
import { TooltipProvider } from "@/components/ui/tooltip";
import { renderWithClient } from "@/test/renderWithClient";

vi.mock("@/hooks/useActionState", async () => (await import("@/test/liveActions")).liveActions);
vi.mock("@/api/client", () => ({ api: { get: vi.fn(), patch: vi.fn() }, errorMessage: (e: Error) => e.message }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const host: GitHost = {
  id: "gh-1",
  key: "git.example.com",
  kind: "forgejo",
  address: "https://git.example.com",
  access: { account: "alice", version: "12.0.1", repositories: 1, has_clone_token: true, has_ca_cert: true, connected_at: "2026-12-01T10:00:00Z" },
};

it.each([
  ["Forget the token for builds", { clone_token: "" }],
  ["Forget the certificate", { ca_cert: "" }],
])("%s says so when the host keeps it", async (name, patch) => {
  vi.mocked(api.patch).mockRejectedValue(new Error("git_hosts:write required"));
  const user = userEvent.setup();
  renderWithClient(
    <TooltipProvider>
      <GitHostRow host={host} />
    </TooltipProvider>,
  );

  await user.click(screen.getByRole("button", { name: "Actions for git.example.com" }));
  await user.click(await screen.findByRole("button", { name }));

  expect(api.patch).toHaveBeenCalledWith("/api/git-hosts/gh-1", patch);
  await waitFor(() => expect(toast.error).toHaveBeenCalledWith("git_hosts:write required"));
});
