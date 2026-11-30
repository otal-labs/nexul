import { DndContext, useDraggable, useSensor, useSensors, type DragStartEvent } from "@dnd-kit/core";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { HoldThenMoveTouchSensor } from "@/components/doc/holdThenMoveTouchSensor";

const TOUCH = { activationConstraint: { delay: 200, tolerance: 8 } };

const Row = ({ menuOpen }: { menuOpen: boolean }) => {
  const { setNodeRef, listeners } = useDraggable({ id: "row" });
  return (
    <div ref={setNodeRef} {...listeners} data-state={menuOpen ? "open" : "closed"}>
      Brief
    </div>
  );
};

const Board = ({ onDragStart, menuOpen = false }: { onDragStart: (event: DragStartEvent) => void; menuOpen?: boolean }) => {
  const sensors = useSensors(useSensor(HoldThenMoveTouchSensor, TOUCH));
  return (
    <DndContext sensors={sensors} onDragStart={onDragStart}>
      <Row menuOpen={menuOpen} />
    </DndContext>
  );
};

// user-event has no touch events, and dnd-kit's touch sensor listens for nothing else.
const touch = (type: "touchStart" | "touchMove" | "touchEnd", el: HTMLElement, x: number) => {
  const point = { clientX: x, clientY: 0 };
  fireEvent[type](el, { touches: type === "touchEnd" ? [] : [point], changedTouches: [point] });
};

const hold = (ms: number) => act(() => vi.advanceTimersByTime(ms));

describe("HoldThenMoveTouchSensor", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("leaves a still hold to the row's long-press menu", () => {
    const onDragStart = vi.fn();
    render(<Board onDragStart={onDragStart} />);
    const row = screen.getByText("Brief");

    touch("touchStart", row, 0);
    hold(800);
    touch("touchEnd", row, 0);

    expect(onDragStart).not.toHaveBeenCalled();
  });

  it("drags once a held touch moves", () => {
    const onDragStart = vi.fn();
    render(<Board onDragStart={onDragStart} />);
    const row = screen.getByText("Brief");

    touch("touchStart", row, 0);
    hold(300);
    touch("touchMove", row, 2);
    expect(onDragStart).not.toHaveBeenCalled();
    touch("touchMove", row, 10);

    expect(onDragStart).toHaveBeenCalledTimes(1);
  });

  it("starts no drag once the long-press menu is open", () => {
    const onDragStart = vi.fn();
    render(<Board onDragStart={onDragStart} menuOpen />);
    const row = screen.getByText("Brief");

    touch("touchStart", row, 0);
    hold(800);
    touch("touchMove", row, 40);

    expect(onDragStart).not.toHaveBeenCalled();
  });
});
