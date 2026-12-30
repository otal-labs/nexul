import { createContext, useMemo, useState } from "react";
import { createStore, useStore, type StoreApi } from "zustand";
import { Gesture, type PanGesture } from "react-native-gesture-handler";
import { useSharedValue, type SharedValue } from "react-native-reanimated";
import { scheduleOnRN } from "react-native-worklets";

import type { BoardStatus } from "@/models/Status";
import type { Ticket } from "@/models/Ticket";

export interface Rect {
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface Lifted {
  ticket: Ticket;
  // Where the card sat on screen when it was picked up.
  from: Rect;
  // Set once the finger lets go: the drop target's index, or -1 to go back.
  landing?: number;
}

// The part of a native view a pick-up reads.
export interface Measurable {
  measureInWindow: (callback: (x: number, y: number, width: number, height: number) => void) => void;
}

interface LiftedState {
  lifted: Lifted | null;
}

export interface BoardDrag {
  // Held outside React state, so a lift re-renders the cards that read it and leaves the rest of the board alone.
  liftedStore: StoreApi<LiftedState>;
  // The row a finger landed on, which a hold picks up.
  touch: (ticket: Ticket, row: Measurable) => void;
  pick: (x: number, y: number) => void;
  lift: (ticket: Ticket, from: Rect) => void;
  release: (target: number) => void;
  clear: () => void;
  // The finger's travel since the pick-up and the drop target under it (-1 for none), on the UI thread.
  tx: SharedValue<number>;
  ty: SharedValue<number>;
  hovered: SharedValue<number>;
  // Where the finger took hold of the card, in the card's own coordinates.
  grab: SharedValue<{ x: number; y: number }>;
  targets: SharedValue<Rect[]>;
  // The board's columns, which are the drop targets in order, and the move a drop or an accessibility action makes.
  statuses: BoardStatus[];
  // The same moves as accessibility actions, by the status a row is in, made once for every row.
  movesFrom: Record<string, { name: string; label: string }[]>;
  move: (ticketId: string, statusId: string) => void;
}

export const BoardDragContext = createContext<BoardDrag | null>(null);

const idle = createStore<LiftedState>(() => ({ lifted: null }));

// The held card, or what a selector reads off it; outside a board nothing is ever held.
export const useLifted = <T,>(drag: BoardDrag | null, select: (lifted: Lifted | null) => T): T =>
  useStore(drag?.liftedStore ?? idle, (s) => select(s.lifted));

export const useBoardDragState = (statuses: BoardStatus[], move: BoardDrag["move"]): BoardDrag => {
  const [liftedStore] = useState(() => createStore<LiftedState>(() => ({ lifted: null })));
  const tx = useSharedValue(0);
  const ty = useSharedValue(0);
  const hovered = useSharedValue(-1);
  const grab = useSharedValue({ x: 0, y: 0 });
  const targets = useSharedValue<Rect[]>([]);
  // Stable, so a card's gesture is not rebuilt mid-drag when the board re-renders around the lifted card.
  const [actions] = useState(() => {
    let touched: { ticket: Ticket; row: Measurable } | null = null;
    // A finger can let go while its row is still being measured; nothing is picked up then.
    let picking = false;
    const lift = (ticket: Ticket, from: Rect) => liftedStore.setState({ lifted: { ticket, from } });
    return {
      touch: (ticket: Ticket, row: Measurable) => {
        touched = { ticket, row };
      },
      pick: (x: number, y: number) => {
        const held = touched;
        if (!held) return;
        picking = true;
        held.row.measureInWindow((left, top, width, height) => {
          // A hold on a section head or the empty end finds the last row touched somewhere else.
          if (!picking || y < top || y > top + height) return;
          grab.set({ x: x - left, y: y - top });
          lift(held.ticket, { x: left, y: top, width, height });
        });
      },
      lift,
      release: (target: number) => {
        picking = false;
        liftedStore.setState(({ lifted }) => ({ lifted: lifted && { ...lifted, landing: target } }));
      },
      clear: () => liftedStore.setState({ lifted: null }),
    };
  });
  return useMemo(() => {
    const others = (from: BoardStatus) => statuses.filter((s) => s.id !== from.id).map((s) => ({ name: s.id, label: `Move to ${s.name}` }));
    const movesFrom = Object.fromEntries(statuses.map((s) => [s.id, others(s)]));
    return { liftedStore, ...actions, tx, ty, hovered, grab, targets, statuses, movesFrom, move };
  }, [liftedStore, actions, tx, ty, hovered, grab, targets, statuses, move]);
};

const hitTest = (rects: Rect[], x: number, y: number) => {
  "worklet";
  return rects.findIndex((r) => x >= r.x && x <= r.x + r.width && y >= r.y && y <= r.y + r.height);
};

// One gesture for the whole list instead of one per row: a row only says which ticket a finger landed on, and a hold that
// lasts picks that one up. A plain swipe still scrolls the board.
export const useBoardGesture = (drag: BoardDrag): PanGesture => {
  const armed = useSharedValue(false);
  // Only the stable parts of the drag go in, so the gesture is not rebuilt while the board re-renders mid-drag.
  const { tx, ty, hovered, targets, pick, release } = drag;
  return useMemo(
    () =>
      Gesture.Pan()
        .activateAfterLongPress(280)
        .onStart((e) => {
          armed.set(true);
          tx.set(0);
          ty.set(0);
          hovered.set(-1);
          scheduleOnRN(pick, e.absoluteX, e.absoluteY);
        })
        .onUpdate((e) => {
          tx.set(e.translationX);
          ty.set(e.translationY);
          hovered.set(hitTest(targets.get(), e.absoluteX, e.absoluteY));
        })
        .onFinalize(() => {
          if (!armed.get()) return;
          armed.set(false);
          scheduleOnRN(release, hovered.get());
        }),
    [armed, tx, ty, hovered, targets, pick, release],
  );
};
