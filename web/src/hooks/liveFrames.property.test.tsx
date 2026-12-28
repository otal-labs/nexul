import { hashKey, matchQuery, QueryClient, QueryClientProvider, QueryObserver } from "@tanstack/react-query";
import { act, renderHook } from "@testing-library/react";
import * as fc from "fast-check";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { createLiveReplay } from "@nexul/client-core/liveReplay";
import { COLUMNS, deliveries, livePlans, orderSteps, playLivePlan, TICKET, ticketSteps, writes, type Loaded, type LiveServer, type Neighbours, type Row, type Step } from "@nexul/client-core/testing/liveWorld";

import { api } from "@/api/client";
import { chatFollower } from "@/hooks/ChatFollower";
import { ticketFollower, useFetchBoardTickets, useUpdateTicketStatus } from "@/hooks/TicketHooks";
import { useBoardActions } from "@/hooks/useBoardActions";
import type { Live } from "@/lib/live";

vi.mock("@/api/client", async (original) => ({ ...(await original<typeof import("@/api/client")>()), api: { patch: vi.fn(), get: vi.fn() } }));
vi.mock("sonner", () => ({ toast: { error: vi.fn(), success: vi.fn() } }));

const openTab = (server: LiveServer) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
  client.setQueryData(["getChatConversations", "ws-1"], [{ id: "c-1" }]);
  client.setQueryData(["getProjectStatuses", "p-1"], COLUMNS);
  vi.mocked(api.get).mockImplementation(async (_url, config) => ({ data: await ((config?.params as { open?: boolean }).open ? server.readOpen() : server.readBoard()) }));
  const ticket = new QueryObserver(client, { queryKey: ["getTicket", TICKET], queryFn: server.readTicket });
  const thread = new QueryObserver(client, { queryKey: ["getChatMessages", "c-1"], queryFn: server.readThread });
  vi.mocked(api.patch).mockImplementation(async (url, body) => {
    const [, , , id = "", field] = String(url).split("/");
    if (field === "position") return { data: await server.placeTicket(id, body as Neighbours) };
    return { data: await server.moveTicket(id, (body as { status: string }).status) };
  });
  const replay = createLiveReplay(client, { hashKey, matchQuery });
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
  const board = renderHook(() => useFetchBoardTickets("p-1"), { wrapper });
  const status = renderHook(() => useUpdateTicketStatus(), { wrapper });
  const drop = renderHook(() => useBoardActions({ projectId: "p-1" }), { wrapper });
  const closers = [board.unmount, ticket.subscribe(() => undefined), thread.subscribe(() => undefined), replay.stop, status.unmount, drop.unmount];
  return {
    follow: (topic: string, payload: unknown) => {
      const follows = [ticketFollower, chatFollower].flatMap((follower) => follower[topic] ?? []);
      expect(follows, `nothing follows ${topic}`).not.toEqual([]);
      replay.follow((live, again) => follows.forEach((follow) => void follow(payload as never, { client: live, again } as unknown as Live)));
    },
    move: (id: string, to: string) => act(() => status.result.current.mutate({ id, status: to })),
    place: (ticketId: string, after: string) => void drop.result.current.dropTicket([{ kind: "reorder", ticketId, order: [after, ticketId] }]),
    reread: () => void client.invalidateQueries(),
    reconnected: () => replay.follow((live) => live.invalidateQueries()),
    shown: () => ({ rows: board.result.current.tickets as Row[] | undefined, doneIn: board.result.current.doneIn, ticket: ticket.getCurrentResult().data, posts: thread.getCurrentResult().data }),
    close: () => {
      closers.forEach((close) => close());
      client.clear();
    },
  };
};

const play = (plan: readonly Step[], loaded: Loaded) => playLivePlan(openTab, (ms) => act(() => vi.advanceTimersByTimeAsync(ms)), plan, loaded);

const endsLikeAFreshRead = (loaded: Loaded) =>
  fc.assert(
    fc.asyncProperty(fc.array(fc.constantFrom<Step>(...writes, ...deliveries), { minLength: 1, maxLength: 14 }), async (plan) => {
      const { shown, held } = await play(plan, loaded);
      expect(shown).toEqual(held);
    }),
  );

describe("an open board, ticket and thread, whatever order frames, answers and the viewer's own moves arrive in", () => {
  beforeEach(() => void vi.useFakeTimers());
  afterEach(() => void vi.useRealTimers());

  it("end like a fresh read when frames land during a refetch", () => endsLikeAFreshRead(true));

  it("end like a fresh read when frames land during the first load", () => endsLikeAFreshRead(false));

  it("end like a fresh read when the board's done column comes in late", () => endsLikeAFreshRead("open"));

  // The viewer's own move against somebody else's goes wrong in a few steps out of thousands, which random plans miss.
  it.each<Loaded>([true, "open"])("end like a fresh read for every order of up to three steps on the open ticket, or on the order of its column (loaded: %s)", async (loaded) => {
    const wrong: unknown[] = [];
    for (const plan of [...livePlans(3, ticketSteps), ...livePlans(3, [...orderSteps, "ownDrop"])]) {
      const { shown, held } = await play(plan, loaded);
      if (JSON.stringify(shown) !== JSON.stringify(held)) wrong.push({ plan, shown, held });
    }
    expect(wrong.slice(0, 3)).toEqual([]);
    // Thousands of plans, so a busy machine needs longer than one test's usual limit.
  }, 60_000);
});
