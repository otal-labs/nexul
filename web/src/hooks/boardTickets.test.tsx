import { notifyManager, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { COLUMNS, dropCard, type Row } from "@nexul/client-core/testing/liveWorld";

import { api } from "@/api/client";
import { ticketFollower, useCreateTicket, useDeleteTicket, useFetchBoardTickets, useUpdateTicketStatus } from "@/hooks/TicketHooks";
import { useBoardActions } from "@/hooks/useBoardActions";
import type { Live } from "@/lib/live";
import type { SaveTicketFormData, Ticket } from "@/models/Ticket";

vi.mock("@/api/client", async (original) => ({ ...(await original<typeof import("@/api/client")>()), api: { patch: vi.fn(), get: vi.fn(), post: vi.fn(), delete: vi.fn() } }));
vi.mock("sonner", () => ({ toast: { error: vi.fn(), success: vi.fn() } }));

const card = (id: string, position: number, more: Partial<Row> = {}): Row => ({
  id, title: id, status: "todo", project_id: "p-1", doc_id: "", category_id: "", position, revision: 1, updated_at: "2026-10-01T10:00:00Z", ...more,
});
const rows = [card("t-1", 0), card("t-2", 1), card("t-3", 0, { status: "done" })];

interface Actions {
  actions: ReturnType<typeof useBoardActions>;
  create: ReturnType<typeof useCreateTicket>;
  remove: ReturnType<typeof useDeleteTicket>;
}

type Answer = (rows: Row[] | Error) => Promise<void>;

// Every list the board asks for waits here, by whether it asked for the open tickets, until the test answers it.
let asked: { open: boolean; answer: Answer }[];

const openBoard = async (cached?: Row[]) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
  client.setQueryData(["getProjectStatuses", "p-1"], COLUMNS);
  if (cached) client.setQueryData(["getTicketsByProject", "p-1"], cached);
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
  const { result } = renderHook(() => ({
    board: useFetchBoardTickets("p-1"), move: useUpdateTicketStatus(), create: useCreateTicket(), remove: useDeleteTicket(), actions: useBoardActions({ projectId: "p-1" }),
  }), { wrapper });
  await act(async () => {});
  return {
    result,
    client,
    follow: (topic: string, payload: unknown) => act(async () => void ticketFollower[topic]?.(payload as never, { client } as Live)),
    columnOf: (id: string) => result.current.board.tickets?.find((t) => t.id === id)?.status,
  };
};

// Without it an answer reaches the screen a timer later than act waits for.
notifyManager.setScheduler((notify) => notify());

beforeEach(() => {
  asked = [];
  vi.mocked(api.patch).mockReset();
  vi.mocked(api.get).mockReset().mockImplementation((_url, config) =>
    new Promise((resolve, reject) => {
      const answer: Answer = (list) => act(async () => (list instanceof Error ? reject(list) : resolve({ data: list })));
      asked.push({ open: !!(config?.params as { open?: boolean }).open, answer });
    }));
});

// The board's own drop, and a new or deleted ticket, each with what the whole list held before it and holds after.
const ownChanges = {
  "a drop": {
    run: async ({ actions }: Actions) => {
      const { rows: after, move } = dropCard(rows, rows[1] as Row, { before_id: "t-1" }, "2026-10-01T10:00:01Z");
      vi.mocked(api.patch).mockResolvedValue({ data: { ...after.find((t) => t.id === "t-2"), order: move.order } });
      void actions.dropTicket([{ kind: "reorder", ticketId: "t-2", order: ["t-2", "t-1"] }]);
    },
    after: ["t-2", "t-1"],
  },
  "a new ticket": {
    run: async ({ create }: Actions) => {
      vi.mocked(api.post).mockResolvedValue({ data: card("t-4", 2) });
      create.mutate({ project_id: "p-1", title: "t-4" } as SaveTicketFormData);
    },
    after: ["t-1", "t-2", "t-4"],
  },
  "a deleted ticket": {
    run: async ({ remove }: Actions) => {
      vi.mocked(api.delete).mockResolvedValue({});
      remove.mutate("t-1");
    },
    after: ["t-2"],
  },
};

describe("a board whose done column is still on its way", () => {
  it.each(Object.entries(ownChanges))("never undoes %s of the viewer's with the whole list from before it", async (_, { run, after }) => {
    const { result } = await openBoard();
    await asked[0]?.answer(rows.slice(0, 2));
    await act(() => run(result.current));
    const open = after.map((id, position) => card(id, position));
    await asked.filter((read) => read.open)[1]?.answer(open);
    const todo = () => (result.current.board.tickets ?? []).filter((t) => t.status === "todo").sort((a, b) => a.position - b.position).map((t) => t.id);
    expect(todo()).toEqual(after);

    await asked[1]?.answer(rows);
    expect(todo(), "the list from before the change").toEqual(after);

    expect(asked.filter((read) => !read.open), "asked for again, once").toHaveLength(2);
    await asked.filter((read) => !read.open)[1]?.answer([...open, rows[2] as Row]);
    expect(result.current.board.doneIn).toBe(true);
    expect(todo()).toEqual(after);
  });

  it("asks for the whole list again when a drop is refused", async () => {
    const { result } = await openBoard();
    await asked[0]?.answer(rows.slice(0, 2));
    vi.mocked(api.patch).mockRejectedValue(new Error("refused"));
    await act(async () => void result.current.actions.dropTicket([{ kind: "status", ticketId: "t-1", status: "done" }]));
    await asked.filter((read) => read.open)[1]?.answer(rows.slice(0, 2));

    await asked.filter((read) => !read.open)[1]?.answer(rows);
    expect(result.current.board).toMatchObject({ tickets: rows, doneIn: true });
  });

  it("reads the open tickets again when a column stops being a done one, since it lacks that column's", async () => {
    const { follow } = await openBoard();
    await asked[0]?.answer(rows.slice(0, 2));
    await follow("status.updated", { status: { id: "done", project_id: "p-1", kind: "review" }, previous_kind: "done" });
    expect(asked.map(({ open }) => open)).toEqual([true, false, true]);
  });

  it("shows the open tickets first, says the done ones aren't in, and then follows the whole list alone", async () => {
    const { result, client } = await openBoard();
    expect(result.current.board).toMatchObject({ tickets: undefined, isPending: true });
    expect(asked.map(({ open }) => open)).toEqual([true]);

    await asked[0]?.answer(rows.slice(0, 2));
    expect(result.current.board).toMatchObject({ tickets: rows.slice(0, 2), doneIn: false, isPending: false });
    expect(asked.map(({ open }) => open)).toEqual([true, false]);

    await asked[1]?.answer(rows);
    expect(result.current.board).toMatchObject({ tickets: rows, doneIn: true });
    expect(client.getQueryData(["getTicketsByProject", "p-1", "open"])).toBeUndefined();
  });

  it("asks for the whole list alone when it was here before", async () => {
    const { result } = await openBoard(rows);
    expect(result.current.board).toMatchObject({ tickets: rows, doneIn: true });
    expect(asked).toEqual([]);
  });

  it("still brings the whole list when the open tickets fail, and keeps the open ones when that fails", async () => {
    const first = await openBoard();
    await asked[0]?.answer(new Error("down"));
    await asked[1]?.answer(rows);
    expect(first.result.current.board).toMatchObject({ tickets: rows, doneIn: true, error: null });

    asked = [];
    const second = await openBoard();
    await asked[0]?.answer(rows.slice(0, 2));
    await asked[1]?.answer(new Error("down"));
    expect(second.result.current.board).toMatchObject({ tickets: rows.slice(0, 2), doneIn: false, error: new Error("down") });
  });

  it("never puts a card back that the viewer moved while the whole list was out", async () => {
    let saved: (answer: { data: Ticket }) => void = () => undefined;
    vi.mocked(api.patch).mockImplementation(() => new Promise((resolve) => { saved = resolve as typeof saved; }));
    const { result, columnOf } = await openBoard();
    await asked[0]?.answer(rows.slice(0, 2));

    act(() => result.current.move.mutate({ id: "t-1", status: "done" }));
    await waitFor(() => expect(columnOf("t-1")).toBe("done"));
    await asked[1]?.answer(rows);
    expect(columnOf("t-1"), "the list from before the move").toBe("done");

    const moved = card("t-1", 1, { status: "done", revision: 2 });
    await act(async () => saved({ data: moved as unknown as Ticket }));
    expect(asked.map(({ open }) => open), "the whole list is asked for again").toEqual([true, false, false]);
    await asked[2]?.answer([moved, ...rows.slice(1)]);
    expect(result.current.board).toMatchObject({ doneIn: true });
    expect(columnOf("t-1")).toBe("done");
  });

  it("keeps a card that went to done while the open tickets are read again", async () => {
    const { follow, columnOf, result } = await openBoard();
    await asked[0]?.answer(rows.slice(0, 2));
    await follow("ticket.status_changed", { ticket: card("t-1", 1, { status: "done", revision: 2 }) });
    await follow("ticket.created", { ticket: card("t-4", 2) });
    await asked.filter(({ open }) => open)[1]?.answer([card("t-2", 1), card("t-4", 2)]);

    expect(result.current.board.doneIn).toBe(false);
    expect(columnOf("t-1")).toBe("done");
    expect(columnOf("t-4")).toBe("todo");
  });

  it("follows a drag among the open cards from its frame, and doesn't read them again for a change to a done one", async () => {
    const { follow, result } = await openBoard();
    await asked[0]?.answer(rows.slice(0, 2));
    const { move } = dropCard(rows, rows[1] as Row, { before_id: "t-1" }, "2026-10-01T10:00:01Z");
    await follow("ticket.position_changed", move);
    await follow("ticket.updated", { ticket: card("t-3", 0, { status: "done", title: "renamed", revision: 2 }) });

    expect([...(result.current.board.tickets ?? [])].sort((a, b) => a.position - b.position).map((t) => t.id)).toEqual(["t-2", "t-1"]);
    expect(asked.map(({ open }) => open)).toEqual([true, false]);

    await follow("ticket.status_changed", { ticket: card("t-3", 2, { revision: 3 }) });
    expect(asked.map(({ open }) => open), "a card that comes back from done is one the open tickets lack").toEqual([true, false, true]);
  });
});
