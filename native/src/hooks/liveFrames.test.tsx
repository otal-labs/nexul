import { hashKey, matchQuery, QueryClient, QueryClientProvider, QueryObserver } from "@tanstack/react-query";
import { act, renderHook } from "@testing-library/react-native";
import type { ReactNode } from "react";

import { createLiveReplay } from "@nexul/client-core/liveReplay";
import { livePlans, orderSteps, playLivePlan, ticketSteps, type LiveServer } from "@nexul/client-core/testing/liveWorld";

import { api } from "@/api/client";
import { getChatMessagesKey } from "@/hooks/ChatHooks";
import { getTicketKey, getTicketsByProjectKey, useUpdateTicketStatus } from "@/hooks/TicketHooks";
import { dispatch } from "@/hooks/useLiveEvents";

jest.mock("expo-secure-store", () => ({ getItem: () => null, setItem: jest.fn(), deleteItemAsync: jest.fn() }));
jest.mock("@/api/client", () => ({ api: { patch: jest.fn() } }));

const openPhone = async (server: LiveServer) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const board = new QueryObserver(client, { queryKey: [getTicketsByProjectKey, "p-1"], queryFn: server.readBoard });
  // Opened from a link, so it is cached under its key and found by the id it holds.
  const ticket = new QueryObserver(client, { queryKey: [getTicketKey, "SHP-1", "acme"], queryFn: server.readTicket });
  const thread = new QueryObserver(client, { queryKey: [getChatMessagesKey, "c-1"], queryFn: server.readThread });
  jest.mocked(api.patch).mockImplementation((path, body) => server.moveTicket(path.split("/")[3] ?? "", (body as { status: string }).status));
  const replay = createLiveReplay(client, { hashKey, matchQuery });
  const status = await renderHook(() => useUpdateTicketStatus(), {
    wrapper: ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>,
  });
  const closers = [board.subscribe(() => undefined), ticket.subscribe(() => undefined), thread.subscribe(() => undefined), replay.stop];
  return {
    follow: (topic: string, payload: unknown) => replay.follow((live, again) => dispatch(live, again)({ topic, type: "event", payload })),
    move: (id: string, to: string) => act(async () => status.result.current.mutate({ id, status: to })),
    reread: () => void client.invalidateQueries(),
    reconnected: () => replay.follow((live) => live.invalidateQueries()),
    shown: () => ({ rows: board.getCurrentResult().data, ticket: ticket.getCurrentResult().data, posts: thread.getCurrentResult().data }),
    close: async () => {
      await status.unmount();
      closers.forEach((close) => close());
      client.clear();
    },
  };
};

describe("an open board, ticket and thread on the phone, for every short order of writes, frames, answers and own moves", () => {
  beforeEach(() => void jest.useFakeTimers());
  afterEach(() => void jest.useRealTimers());

  test.each([
    ["two steps, during a refetch", livePlans(2), true],
    ["two steps, during the first load", livePlans(2), false],
    ["three steps on the open ticket", livePlans(3, ticketSteps), true],
    ["three steps on the order of its column", livePlans(3, orderSteps), true],
  ])("end like a fresh read after up to %s", async (_, plans, loaded) => {
    const wrong: unknown[] = [];
    for (const plan of plans) {
      const { shown, held } = await playLivePlan(openPhone, (ms) => act(() => jest.advanceTimersByTimeAsync(ms)), plan, loaded);
      if (JSON.stringify(shown) !== JSON.stringify(held)) wrong.push({ plan, shown, held });
    }
    expect(wrong.slice(0, 3)).toEqual([]);
    // Thousands of plans, so a busy machine needs longer than one test's usual limit.
  }, 60_000);
});
