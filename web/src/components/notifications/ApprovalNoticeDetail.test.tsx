import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import type { Approval } from "@nexul/client-core/approval";

import { api } from "@/api/client";
import { ApprovalNoticeDetail } from "@/components/notifications/ApprovalNoticeDetail";

vi.mock("@/api/client", () => ({ api: { get: vi.fn(), post: vi.fn() }, errorMessage: vi.fn() }));

afterEach(() => vi.useRealTimers());

const call = (over: Partial<Approval>): Approval => ({
  id: "a-1", token_id: "tok-1", token_name: "Acme bot", user_id: "u-me", tool: "stack_deploy", arguments: {}, status: "pending",
  created_at: "2026-10-01T10:00:00Z", expires_at: "2026-10-01T10:30:00Z", ...over,
});

it.each([
  ["Waiting for you", call({}), "nobody answered, so it did not run"],
  ["Approved", call({ status: "approved", decided_at: "2026-10-01T10:20:00Z" }), "approved, but the agent did not call it again in time"],
])("turns a call that said %s into an expired one when its time runs out, with no answer from the server", async (before, approval, after) => {
  vi.useFakeTimers({ now: new Date("2026-10-01T10:29:58Z"), shouldAdvanceTime: true });
  vi.mocked(api.get).mockResolvedValue({ data: { items: [approval], total: 1 } });
  render(
    <QueryClientProvider client={new QueryClient()}>
      <ApprovalNoticeDetail tokenId="tok-1" />
    </QueryClientProvider>,
  );
  expect(await screen.findByText(before)).toBeInTheDocument();

  await act(() => vi.advanceTimersByTimeAsync(3_000));

  expect(screen.getByText("Expired")).toBeInTheDocument();
  expect(screen.getByText(after, { exact: false })).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Approve once" })).toBeNull();
  expect(api.get).toHaveBeenCalledTimes(1);
  vi.mocked(api.get).mockClear();
});
