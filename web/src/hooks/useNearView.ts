import { useCallback, useState } from "react";

// How far beyond the pane counts as near, in pane heights each way: a head start on being scrolled to.
const HEAD_START = "100%";

// The pane an element scrolls in, null for the page. The margin has to be the pane's: an ancestor that clips cuts off the page's.
const paneOf = (element: Element): Element | null => {
  let pane = element.parentElement;
  while (pane && !/auto|scroll/.test(getComputedStyle(pane).overflowY)) pane = pane.parentElement;
  return pane;
};

// Whether the element that takes the ref has come near what is on screen; it stays true from then on.
export const useNearView = () => {
  const [near, setNear] = useState(false);
  const ref = useCallback(
    (element: Element | null) => {
      if (!element || near) return undefined;
      const observer = new IntersectionObserver((entries) => entries.some((entry) => entry.isIntersecting) && setNear(true), {
        root: paneOf(element),
        rootMargin: HEAD_START,
      });
      observer.observe(element);
      return () => observer.disconnect();
    },
    [near],
  );
  return [ref, near] as const;
};
