import { useEffect, useState, type KeyboardEvent, type RefObject } from "react";

import type { HistoryCompare } from "@/hooks/HistoryCompareHooks";

const STEP_KEYS: Record<string, number> = { "[": -1, "]": 1 };

// Moves the version's own scroller and never the page around it, which scrollIntoView would; no change means the top.
const scrollToChange = (scroller: HTMLElement | null, change: HTMLElement | null | undefined) => {
  if (!scroller) return;
  const padding = parseFloat(getComputedStyle(scroller).scrollPaddingTop) || 0;
  const offset = change ? change.getBoundingClientRect().top - scroller.getBoundingClientRect().top - padding : -scroller.scrollTop;
  scroller.scrollTop += offset;
};

// The stepper over a version's changes: its position, the hop to a change, and the `[` and `]` keys that make one.
export const useChangeStepper = (scroller: RefObject<HTMLElement | null>, { runs, changes }: Pick<HistoryCompare, "runs" | "changes">) => {
  const [hopped, setHopped] = useState({ runs, step: 1 });
  // New text starts again at its first change.
  const step = hopped.runs === runs ? hopped.step : 1;

  const run = (n: number) => scroller.current?.querySelector<HTMLElement>(`[data-change="${n}"]`);

  // New text to read opens on its first change, or at the top when there is none.
  useEffect(() => {
    const first = scroller.current?.querySelector<HTMLElement>('[data-change="1"]');
    scrollToChange(scroller.current, first);
  }, [scroller, runs]);

  const hop = (to: number) => {
    const next = Math.min(Math.max(to, 1), changes);
    const target = run(next);
    setHopped({ runs, step: next });
    if (target) scrollToChange(scroller.current, target);
    target?.focus({ preventScroll: true });
  };

  const onKeyDown = (event: KeyboardEvent) => {
    const direction = STEP_KEYS[event.key];
    if (!direction || changes === 0 || event.metaKey || event.ctrlKey || event.altKey) return;
    event.preventDefault();
    hop(step + direction);
  };

  return { step, hop, onKeyDown };
};
