import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { toast } from "sonner";
import { beforeEach, expect, it, vi } from "vitest";

import { useChange } from "@/hooks/useChange";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

beforeEach(() => vi.clearAllMocks());

const setup = (mutationFn: (id: string) => Promise<string>) => {
  const client = new QueryClient();
  const steps: string[] = [];
  vi.spyOn(client, "invalidateQueries").mockImplementation(async (filters) => {
    steps.push(`reads ${String(filters?.queryKey)}`);
    await Promise.resolve();
    steps.push(`read ${String(filters?.queryKey)}`);
  });
  vi.mocked(toast.success).mockImplementation((message) => steps.push(`says ${String(message)}`));
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
  const { result } = renderHook(
    () => useChange({ mutationFn, refresh: (saved, id) => [["list"], ["row", id, saved]], done: (saved) => `${saved} saved` }),
    { wrapper },
  );
  return { steps, change: () => act(() => result.current.mutateAsync("1").catch(() => undefined)) };
};

it("reads each key again in turn, then says it is done", async () => {
  const { steps, change } = setup(async () => "Acme");
  await change();
  expect(steps).toEqual(["reads list", "read list", "reads row,1,Acme", "read row,1,Acme", "says Acme saved"]);
  expect(toast.error).not.toHaveBeenCalled();
});

it("says why a refused change failed, and reads nothing", async () => {
  const { steps, change } = setup(() => Promise.reject(new Error("no access")));
  await change();
  expect(steps).toEqual([]);
  expect(toast.error).toHaveBeenCalledWith("no access");
});
