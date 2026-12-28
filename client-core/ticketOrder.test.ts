import * as fc from "fast-check";
import { describe, expect, it } from "vitest";

import { dropCard, type Row } from "@nexul/client-core/testing/liveWorld";
import { isOlderCopy, keepPlace, moveTicketInList, orderCheck, withShownFields, type TicketMove } from "@nexul/client-core/ticketOrder";

const at = "2026-10-01T10:00:00Z";
const card = (id: string, position: number, more: Partial<Row> = {}): Row => ({
  id, position, title: id, status: "todo", category_id: "", project_id: "p-1", doc_id: "", revision: 1, updated_at: at, ...more,
});
const places = (cards: Row[] | undefined) => cards && Object.fromEntries(cards.map(({ id, position }) => [id, position]));

// t-3 goes between t-1 and t-2, which makes room.
const board = [card("t-1", 0), card("t-2", 1), card("t-3", 2), card("t-4", 1, { status: "done" })];
const { move } = dropCard(board, board[2] as Row, { after_id: "t-1" }, at);

describe("orderCheck", () => {
  // internal/tickets/order_test.go expects the same numbers of the same cards.
  it("agrees with the server's", () => {
    expect(orderCheck([])).toBe(2166136261);
    expect(orderCheck([card("t-3", 1204), card("01a2bb38-ef80-7b99-bc09-6cd6a8ce701e", 0), card("t-2", 17)])).toBe(1782331118);
  });
});

describe("moveTicketInList", () => {
  it("moves the card and those that made room for it, and nothing in another column", () => {
    const after = moveTicketInList(board, move);
    expect(places(after)).toEqual({ "t-1": 0, "t-3": 1, "t-2": 2, "t-4": 1 });
    expect(after?.[2]).toMatchObject({ revision: 2, updated_at: move.updated_at });
    expect(moveTicketInList(after ?? [], move)).toEqual(after);
  });

  const second = board.map((t) => (t.id === "t-2" ? { ...t, position: 0 } : t));
  it.each<[string, Row[], TicketMove]>([
    ["an older server says nothing of the others", board, { ...move, order: undefined }],
    ["the card isn't held", board.filter((t) => t.id !== "t-3"), move],
    ["the card is held in another column", board.map((t) => (t.id === "t-3" ? { ...t, status: "done" } : t)), move],
    ["a change of the card was missed", board, { ...move, revision: 3 }],
    ["the card has moved on", board.map((t) => (t.id === "t-3" ? { ...t, revision: 5 } : t)), move],
    ["an older server gave the card no revision", board.map((t) => ({ ...t, revision: undefined }) as unknown as Row), move],
    ["two cards share a place", second, move],
    ["a card came that the move knew nothing of", [...board, card("t-9", 9)], move],
  ])("asks for a read when %s", (_, held, frame) => {
    expect(moveTicketInList(held, frame)).toBeUndefined();
  });
});

describe("the copies of a ticket", () => {
  it("are told apart by revision within one second, and by time without one", () => {
    expect(isOlderCopy(card("t-1", 0), card("t-1", 0, { revision: 2 }))).toBe(true);
    expect(isOlderCopy(card("t-1", 0, { revision: 2 }), card("t-1", 0, { updated_at: "2026-10-01T10:00:09Z" }))).toBe(false);
    expect(isOlderCopy({ updated_at: at }, { updated_at: "2026-10-01T10:00:09Z" })).toBe(true);
  });

  it("keep the place shown while the ticket stays in its cell, and take the new one when it leaves", () => {
    const answer = card("t-1", 4, { revision: 2 });
    expect(keepPlace(answer, card("t-1", 5)).position).toBe(5);
    expect(keepPlace(answer, card("t-1", 5, { status: "done" })).position).toBe(4);
    expect(keepPlace(answer, withShownFields(card("t-1", 5, { status: "done" }), { status: "todo" })).position).toBe(4);
  });
});

const ids = Array.from({ length: 7 }, (_, i) => `t-${i}`);
const start = ids.map((id, i) => card(id, i % 4, { status: i < 4 ? "todo" : "done" }));
const cellOf = (cards: Row[], { status }: { status: string }) => places(cards.filter((t) => t.status === status));

// Each step is somebody's drag, aimed by what their own board showed, or the arrival of a frame that is on its way.
const drags = fc.record({ card: fc.nat(6), next: fc.nat(6), below: fc.boolean() });
const arrival = fc.record({ pick: fc.nat(3), fate: fc.constantFrom("comes", "comes", "comes", "comes twice", "is lost") });

describe("drags by several people, their frames late, doubled and lost", () => {
  it("leave the server's order, or ask for a read", () => {
    fc.assert(
      fc.property(fc.array(fc.oneof(drags, arrival), { maxLength: 40 }), (steps) => {
        let server = start;
        let shown = start;
        const waiting: { move: TicketMove; cell: ReturnType<typeof cellOf> }[] = [];
        const drag = (id: string, next: string, below: boolean) => {
          const { rows, move: frame } = dropCard(server, server.find((t) => t.id === id) as Row, below ? { after_id: next } : { before_id: next }, at);
          server = rows;
          waiting.push({ move: frame, cell: cellOf(rows, frame) });
        };
        const arrive = ({ move: frame, cell }: (typeof waiting)[number]) => {
          const followed = moveTicketInList(shown, frame);
          // What is followed is the column as the server had it right after the move, never an order of the client's own.
          if (followed) expect(cellOf(followed, frame)).toEqual(cell);
          shown = followed ?? server;
        };
        for (const step of steps) {
          if ("card" in step) drag(ids[step.card] as string, ids[step.next] as string, step.below);
          if ("card" in step || waiting.length === 0) continue;
          const [frame] = waiting.splice(step.pick % waiting.length, 1) as [(typeof waiting)[number]];
          if (step.fate !== "is lost") arrive(frame);
          if (step.fate === "comes twice") arrive(frame);
        }
        // Whatever was lost shows in the next move of the same column.
        for (const last of ["t-0", "t-4"]) {
          drag(last, "", true);
          arrive(waiting.pop() as (typeof waiting)[number]);
        }
        expect(places(shown)).toEqual(places(server));
      }),
    );
  });

  it("need no read at all when every frame comes once and in order", () => {
    fc.assert(
      fc.property(fc.array(drags, { maxLength: 30 }), (steps) => {
        let server = start;
        let shown = start;
        for (const step of steps) {
          const held = server.find((t) => t.id === ids[step.card]) as Row;
          const { rows, move: frame } = dropCard(server, held, step.below ? { after_id: ids[step.next] } : { before_id: ids[step.next] }, at);
          server = rows;
          const followed = moveTicketInList(shown, frame);
          expect(followed).toBeDefined();
          shown = followed ?? [];
        }
        expect(shown).toEqual(server);
      }),
    );
  });
});
