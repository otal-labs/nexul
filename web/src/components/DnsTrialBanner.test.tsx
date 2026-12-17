import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { DnsTrialBanner } from "@/components/DnsTrialBanner";
import { resetViewer, viewer } from "@/test/viewerActions";

const mocks = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  errorMessage: vi.fn(),
  toast: { success: vi.fn(), error: vi.fn() },
}));

vi.mock("@/api/client", () => ({
  api: { get: mocks.get, post: mocks.post },
  errorMessage: mocks.errorMessage,
}));
vi.mock("sonner", () => ({ toast: mocks.toast }));
vi.mock("@/hooks/useActionState", async () => (await import("@/test/viewerActions")).mockedActionState);
vi.mock("@/hooks/WorkspaceHooks", () => ({ useHasPermission: () => true }));

const failed = {
  id: "tr-1",
  gateway_id: "gw-1",
  label: "app.example.com",
  state: "failed",
  deadline: "2026-12-10T12:01:00Z",
  created_at: "2026-12-10T12:00:00Z",
  left: ["exposure app.example.com", "gateway on host1"],
};

const renderBanner = () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <DnsTrialBanner />
    </QueryClientProvider>,
  );
};

describe("DnsTrialBanner", () => {
  beforeEach(() => {
    resetViewer();
    viewer.instance = ["dns:read", "dns:write", "dns:delete"];
    mocks.get.mockReset();
    mocks.post.mockReset();
    mocks.get.mockResolvedValue({ data: [failed] });
    mocks.post.mockResolvedValue({ data: failed });
  });

  it("keeps a failed revert in view with what it left, and retries it", async () => {
    renderBanner();
    expect(await screen.findByText(/Still in place: exposure app\.example\.com, gateway on host1\./)).toBeInTheDocument();

    await userEvent.click(screen.getByRole("button", { name: "Retry revert" }));
    expect(mocks.post).toHaveBeenCalledWith("/api/dns/trials/tr-1/revert");
  });

  it("keeps what a failed revert left", async () => {
    renderBanner();
    await userEvent.click(await screen.findByRole("button", { name: "Keep what's left" }));
    expect(mocks.post).toHaveBeenCalledWith("/api/dns/trials/tr-1/confirm");
  });
});
