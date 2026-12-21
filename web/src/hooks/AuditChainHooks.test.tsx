import { act, renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { toast } from "sonner";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { useCheckAuditChain } from "@/hooks/AuditChainHooks";

vi.mock("@/api/client", () => ({ api: { get: vi.fn() }, errorMessage: (e: Error) => e.message }));
vi.mock("sonner", () => ({ toast: { error: vi.fn() } }));

// Each page waits until the test lets it land, so the walk's next request is the signal, not a clock.
const pending: Array<() => void> = [];
const pagesAsked = () => vi.mocked(api.get).mock.calls.length;
const landNext = async () => {
  await waitFor(() => expect(pending.length).toBeGreaterThan(0));
  await act(async () => pending.shift()!());
};

const render = () => {
  const client = new QueryClient();
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
  return renderHook(() => useCheckAuditChain(), { wrapper });
};

describe("the web audit chain check", () => {
  beforeEach(() => {
    pending.length = 0;
    vi.mocked(api.get).mockReset();
    vi.mocked(toast.error).mockReset();
    vi.mocked(api.get).mockImplementation(
      (_url, config) =>
        new Promise((resolve) => pending.push(() => resolve({ data: { intact: true, checked: 1000, next: ((config?.params as { after?: number } | undefined)?.after ?? 0) + 1 } }))),
    );
  });

  it("asks for no further page once the settings card is gone", async () => {
    const { result, unmount } = render();
    act(() => result.current.check.mutate());
    await landNext();
    await waitFor(() => expect(pagesAsked()).toBe(2));

    unmount();
    await landNext();

    expect(pagesAsked()).toBe(2);
    expect(toast.error).not.toHaveBeenCalled();
  });

  it("stops the earlier walk when Check is pressed again", async () => {
    const { result } = render();
    act(() => result.current.check.mutate());
    await landNext();
    await waitFor(() => expect(pagesAsked()).toBe(2));

    act(() => result.current.check.mutate());
    await waitFor(() => expect(pagesAsked()).toBe(3));
    await landNext();

    expect(pagesAsked()).toBe(3);
    expect(toast.error).not.toHaveBeenCalled();
  });
});
