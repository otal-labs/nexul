type Waiting = Map<string, ReturnType<typeof setTimeout>>;

const bursts = new Set<Waiting>();

// Runs only the last call per key, once calls for it have stopped for quietMs, so a burst of frames costs one read.
export const createAfterBurst = (quietMs: number) => {
  const waiting: Waiting = new Map();
  bursts.add(waiting);
  return (key: string, run: () => void) => {
    clearTimeout(waiting.get(key));
    const timer = setTimeout(() => {
      waiting.delete(key);
      run();
    }, quietMs);
    waiting.set(key, timer);
  };
};

// Drops every read still waiting: whoever stops following frames, a sign-out or a finished test, must not read after it.
export const cancelBursts = () => {
  for (const waiting of bursts) {
    for (const timer of waiting.values()) clearTimeout(timer);
    waiting.clear();
  }
};

// One action can save many rows, each with its own frame: a drag every card it moved, an inbox every notice marked read.
export const burstQuietMs = 250;
