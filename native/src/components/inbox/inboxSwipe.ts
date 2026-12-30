import { createContext, useMemo, useState } from "react";
import { Gesture } from "react-native-gesture-handler";
import { useSharedValue, withSequence, withTiming, type SharedValue } from "react-native-reanimated";
import { scheduleOnRN } from "react-native-worklets";
import { createStore, type StoreApi } from "zustand";

import type { Notification } from "@/models/Notification";

export const ACTION_WIDTH = 96;
const FRICTION = 1.5;
const OPENS_AT = 56;
// How much of the finger's speed counts as distance, so a short flick opens a row too.
const TOSS = 0.05;

export interface InboxSwipe {
  // The row being pulled, outside React state so a pull renders that row alone.
  pulled: StoreApi<{ id: string | undefined }>;
  x: SharedValue<number>;
  // The row a finger landed on, and what pulling it open does.
  touch: (notification: Notification, flip: (notification: Notification) => void) => void;
}

export const InboxSwipeContext = createContext<InboxSwipe | null>(null);

// One for the list, since one per row was most of a row's cost, and one mounted on the touch would miss it: handlers are picked as the finger lands.
export const useInboxSwipe = () => {
  const x = useSharedValue(0);
  const [row] = useState(() => {
    const pulled = createStore<{ id: string | undefined }>(() => ({ id: undefined }));
    let touched: { notification: Notification; flip: (notification: Notification) => void } | undefined;
    return {
      pulled,
      touch: (notification: Notification, flip: (notification: Notification) => void) => {
        touched = { notification, flip };
      },
      // Asked as a finger lands, before any row hears of it, so a pull on a section's head moves nothing. Never takes the touch.
      forget: () => {
        touched = undefined;
        return false;
      },
      pull: () => pulled.setState({ id: touched?.notification.id }),
      open: () => touched?.flip(touched.notification),
      rest: () => pulled.setState({ id: undefined }),
    };
  });
  const gesture = useMemo(
    () =>
      Gesture.Pan()
        .withTestId("inbox-swipe")
        .activeOffsetX(-12)
        .failOffsetX(12)
        .failOffsetY([-12, 12])
        .onStart(() => {
          x.set(0);
          scheduleOnRN(row.pull);
        })
        .onUpdate((e) => x.set(Math.max(-ACTION_WIDTH, Math.min(0, e.translationX / FRICTION))))
        .onEnd((e, done) => {
          const opens = done && (e.translationX + TOSS * e.velocityX) / FRICTION < -OPENS_AT;
          if (opens) scheduleOnRN(row.open);
          const home = withTiming(0, { duration: 180 }, (finished) => {
            if (finished) scheduleOnRN(row.rest);
          });
          x.set(opens ? withSequence(withTiming(-ACTION_WIDTH, { duration: 120 }), home) : home);
        }),
    [row, x],
  );
  const swipe = useMemo((): InboxSwipe => ({ pulled: row.pulled, touch: row.touch, x }), [row, x]);
  return { swipe, gesture, forget: row.forget };
};
