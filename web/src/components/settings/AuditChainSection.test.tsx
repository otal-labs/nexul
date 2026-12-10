import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { expect, it, vi } from "vitest";

import { AuditChainSection } from "@/components/settings/AuditChainSection";

vi.mock("@/hooks/useActionState", async () => (await import("@/test/liveActions")).liveActions);

const mocks = vi.hoisted(() => ({ get: vi.fn() }));

vi.mock("@/api/client", () => ({ api: { get: mocks.get }, errorMessage: (err: unknown) => (err as Error).message }));

vi.mock("sonner", () => ({ toast: { error: vi.fn() } }));

it("Check chain follows next to the head and names the row where a later page breaks", async () => {
  mocks.get.mockImplementation((_url: string, config?: { params?: { after?: number } }) => {
    if (!config?.params?.after) return Promise.resolve({ data: { intact: true, checked: 1000, next: 1000, unchained: 3, head: { seq: 1000, hash: "aa", created_at: "2026-12-10T00:00:00Z" } } });
    return Promise.resolve({ data: { intact: false, checked: 4, break: { seq: 1005, id: "a-1005", reason: "changed" }, head: { seq: 1004, hash: "bb", created_at: "2026-12-10T00:00:00Z" } } });
  });
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter>
        <AuditChainSection />
      </MemoryRouter>
    </QueryClientProvider>,
  );

  await userEvent.click(screen.getByRole("button", { name: "Check chain" }));

  expect(await screen.findByText("Broken at #1005")).toBeInTheDocument();
  expect(screen.getByText(/row a-1005: it, or the row before it, was changed/)).toBeInTheDocument();
  expect(mocks.get).toHaveBeenCalledWith("/api/audit/verify", { params: { after: 1000 } });
});
