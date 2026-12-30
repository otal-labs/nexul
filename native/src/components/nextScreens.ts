// The screens a tap from the first one opens. Metro runs a module the first time it is asked for, 121 of them for a ticket.
const SCREENS = [
  () => import("@/components/board/TicketScreen"),
  () => import("@/components/chat/ChatThreadScreen"),
  () => import("@/components/board/BoardScreen"),
  () => import("@/components/deploys/DeploysScreen"),
  () => import("@/components/deploys/StackScreen"),
];

// One at a time, each in its own idle moment, so a tap in between waits for one screen's code at most.
export const loadNextScreens = (screens: (() => unknown)[] = SCREENS) => {
  const waiting = [...screens];
  let idle = 0;
  const loadOne = () => {
    waiting.shift()?.();
    if (waiting.length > 0) idle = requestIdleCallback(loadOne);
  };
  idle = requestIdleCallback(loadOne);
  return () => cancelIdleCallback(idle);
};
