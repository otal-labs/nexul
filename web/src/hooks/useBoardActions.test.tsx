import { QueryClient, QueryClientProvider, QueryObserver } from "@tanstack/react-query";
import { act, renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { dropCard, type Row } from "@nexul/client-core/testing/liveWorld";

import { api } from "@/api/client";
import type { DragMoveAction } from "@/components/board/dragMove";
import { useBoardActions } from "@/hooks/useBoardActions";

vi.mock("@/api/client", () => ({ api: { patch: vi.fn(), post: vi.fn(), delete: vi.fn() }, errorMessage: () => "refused" }));
vi.mock("sonner", () => ({ toast: { error: vi.fn(), success: vi.fn() } }));

const at = "2026-10-01T10:00:00Z";
const card = (id: string, position: number, status = "todo"): Row => ({
  id, position, title: id, status, category_id: "", project_id: "p-1", doc_id: "", revision: 1, updated_at: at,
});

// The board as the server holds it, a card's own writes to it, and how often the open board asked for it again.
const openBoard = async () => {
  let rows = [card("t-1", 0), card("t-2", 1), card("t-3", 2), card("t-4", 0, "doing")];
  const held = (url: string) => rows.find((t) => t.id === url.split("/")[3]) as Row;
  const elsewhere = (id: string, before_id: string) => {
    rows = dropCard(rows, rows.find((t) => t.id === id) as Row, { before_id }, at).rows;
  };
  vi.mocked(api.patch).mockImplementation((url, body) => {
    const ticket = held(url);
    if (url.endsWith("/position")) {
      const dropped = dropCard(rows, ticket, body as object, at);
      rows = dropped.rows;
      return Promise.resolve({ data: { ...held(url), order: dropped.move.order } });
    }
    const { status } = body as { status: string };
    const position = rows.filter((t) => t.status === status).length;
    rows = rows.map((t) => (t === ticket ? { ...t, status, position, revision: t.revision + 1 } : t));
    return Promise.resolve({ data: held(url) });
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const read = vi.fn(() => Promise.resolve(rows));
  const board = new QueryObserver(client, { queryKey: ["getTicketsByProject", "p-1"], queryFn: read });
  board.subscribe(() => undefined);
  await vi.waitFor(() => expect(board.getCurrentResult().data).toBeDefined());
  read.mockClear();
  const { result } = renderHook(() => useBoardActions({ projectId: "p-1" }), {
    wrapper: ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>,
  });
  return {
    read,
    elsewhere,
    drop: (...actions: DragMoveAction[]) => act(() => result.current.dropTicket(actions)),
    shownAsHeld: () => expect(board.getCurrentResult().data).toEqual(rows),
  };
};

describe("dropping a card", () => {
  beforeEach(() => void vi.clearAllMocks());

  it("shows the server's order from the answers alone, in its column and in another", async () => {
    const { drop, read, shownAsHeld } = await openBoard();
    await drop({ kind: "reorder", ticketId: "t-3", order: ["t-1", "t-3", "t-2"] });
    shownAsHeld();
    await drop({ kind: "status", ticketId: "t-1", status: "doing" }, { kind: "reorder", ticketId: "t-1", order: ["t-1", "t-4"] });
    shownAsHeld();
    expect(read).not.toHaveBeenCalled();
  });

  it("reads the board once when somebody else's drag is in the answer", async () => {
    const { drop, read, elsewhere, shownAsHeld } = await openBoard();
    elsewhere("t-2", "t-1");
    await drop({ kind: "reorder", ticketId: "t-3", order: ["t-3", "t-1", "t-2"] });
    expect(read).toHaveBeenCalledOnce();
    shownAsHeld();
  });

  it("reads the board once when a step is refused, or answers with no ticket", async () => {
    const { drop, read, shownAsHeld } = await openBoard();
    vi.mocked(api.patch).mockRejectedValueOnce(new Error("refused"));
    await drop({ kind: "status", ticketId: "t-1", status: "doing" }, { kind: "reorder", ticketId: "t-1", order: ["t-1", "t-4"] });
    expect(read).toHaveBeenCalledOnce();
    vi.mocked(api.post).mockResolvedValue({ data: undefined });
    await drop({ kind: "category", ticketId: "t-1", categoryId: "cat-1" }, { kind: "reorder", ticketId: "t-1", order: ["t-1", "t-2"] });
    expect(read).toHaveBeenCalledTimes(2);
    shownAsHeld();
  });
});
