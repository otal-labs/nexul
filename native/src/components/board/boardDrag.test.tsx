import { act, render } from "@testing-library/react-native";
import { createRef, useImperativeHandle, type Ref } from "react";

import { BoardDragContext, useBoardDragState, type BoardDrag } from "@/components/board/boardDrag";
import { TicketRow } from "@/components/board/TicketRow";
import { StatusGlyph } from "@/components/StatusGlyph";
import type { BoardStatus } from "@/models/Status";
import type { Ticket } from "@/models/Ticket";

// Every row body draws its stage once per render, so the glyph's call count is the rows' render count.
jest.mock("@/components/StatusGlyph", () => ({ StatusGlyph: jest.fn(() => null) }));

const statuses: BoardStatus[] = [
  { id: "st-todo", name: "Todo", position: 0, kind: "backlog" },
  { id: "st-done", name: "Done", position: 1, kind: "done" },
];
const tickets: Ticket[] = Array.from({ length: 20 }, (_, i) => ({
  id: `t-${i}`,
  project_id: "p-1",
  type_id: "",
  title: `Ticket ${i}`,
  status: "st-todo",
  position: i,
  number: i,
  developer: "",
  tester: "",
  labels: null,
})) as unknown as Ticket[];
const move = jest.fn();

const Board = ({ ref }: { ref: Ref<BoardDrag> }) => {
  const state = useBoardDragState(statuses, move);
  useImperativeHandle(ref, () => state, [state]);
  return (
    <BoardDragContext value={state}>
      {tickets.map((ticket) => (
        <TicketRow key={ticket.id} ticket={ticket} stage="backlog" projectPrefix="NEX" typeName={undefined} onOpen={move} />
      ))}
    </BoardDragContext>
  );
};

test("picking up, dropping and settling a row re-renders that row alone, not the board's other rows", async () => {
  const drag = createRef<BoardDrag>();
  await render(<Board ref={drag} />);
  const renders = jest.mocked(StatusGlyph);
  const mounted = renders.mock.calls.length;
  const from = { x: 0, y: 0, width: 300, height: 80 };
  const [held] = tickets;

  await act(async () => drag.current?.lift(held!, from));
  await act(async () => drag.current?.release(-1));
  await act(async () => drag.current?.clear());

  // The held row dims on lift and comes back on clear; the other 19 never render again.
  expect(renders.mock.calls.length - mounted).toBeLessThanOrEqual(2);
});

describe("a hold on the list picks up the row under the finger", () => {
  const rowAt = (measured: { report?: () => void }) => ({
    measureInWindow: (callback: (x: number, y: number, width: number, height: number) => void) => {
      measured.report = () => callback(0, 200, 360, 48);
    },
  });
  const held = (drag: BoardDrag | null) => drag?.liftedStore.getState().lifted;

  test("and none when the finger is elsewhere, on a section head", async () => {
    const drag = createRef<BoardDrag>();
    await render(<Board ref={drag} />);
    const measured: { report?: () => void } = {};
    drag.current?.touch(tickets[3]!, rowAt(measured));

    drag.current?.pick(40, 600);
    measured.report?.();
    expect(held(drag.current)).toBeNull();

    drag.current?.pick(40, 220);
    await act(async () => measured.report?.());
    expect(held(drag.current)?.ticket.id).toBe("t-3");
  });

  test("and leaves nothing held when the finger let go before the row was measured", async () => {
    const drag = createRef<BoardDrag>();
    await render(<Board ref={drag} />);
    const measured: { report?: () => void } = {};
    drag.current?.touch(tickets[3]!, rowAt(measured));

    drag.current?.pick(40, 220);
    drag.current?.release(-1);
    measured.report?.();

    expect(held(drag.current)).toBeNull();
  });
});
