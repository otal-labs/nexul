import { useCallback, useRef } from "react";

import { useLatestCallback } from "@/hooks/useLatestCallback";

// Ignores calls until the running one settles. A ref, since a held key repeats before a disabled button has rendered.
export const useOneAtATime = <Args extends unknown[]>(fn: (...args: Args) => Promise<unknown>) => {
  const running = useRef(false);
  const latest = useLatestCallback(fn);
  return useCallback(
    async (...args: Args) => {
      if (running.current) return;
      running.current = true;
      try {
        await latest(...args);
      } finally {
        running.current = false;
      }
    },
    [latest],
  );
};
