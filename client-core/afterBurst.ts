// Runs only the last call per key, once calls for it have stopped for quietMs, so a burst of frames costs one read.
export const createAfterBurst = (quietMs: number) => {
  const waiting = new Map<string, ReturnType<typeof setTimeout>>();
  return (key: string, run: () => void) => {
    clearTimeout(waiting.get(key));
    const timer = setTimeout(() => {
      waiting.delete(key);
      run();
    }, quietMs);
    waiting.set(key, timer);
  };
};

// One action can save many rows, each with its own frame: a drag every card it moved, an inbox every notice marked read.
export const burstQuietMs = 250;
