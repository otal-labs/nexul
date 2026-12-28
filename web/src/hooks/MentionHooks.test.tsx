import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { refsKey, useResolveMentions } from "@/hooks/MentionHooks";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  errorMessage: vi.fn(),
}));

beforeEach(() => {
  vi.mocked(api.get).mockReset();
  vi.mocked(api.post).mockReset();
});

const wrapper = ({ children }: { children: React.ReactNode }) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
};

describe("MentionHooks", () => {
  it("refsKey is order-independent so all chips share one batch query", () => {
    expect(refsKey([{ type: "ticket", id: "t-1" }, { type: "doc", id: "d-9" }])).toBe(
      refsKey([{ type: "doc", id: "d-9" }, { type: "ticket", id: "t-1" }]),
    );
  });

  it("useResolveMentions is disabled for an empty ref set", async () => {
    const { result } = renderHook(() => useResolveMentions([]), { wrapper });
    expect(result.current.isFetching).toBe(false);
    expect(api.post).not.toHaveBeenCalled();
  });
});
