const TICK_MS = 30_000;
// A hidden tab's timers run once a minute at the slowest, so a longer gap means the computer slept.
const SLEPT_MS = 120_000;

// Runs when the network went away, came back, or the computer woke. An open socket hears of none of these: it can be
// dead for minutes and still look open, so whoever holds one opens it again. Returns what stops the listening.
export const onNetworkChange = (run: () => void): (() => void) => {
  let last = Date.now();
  const tick = setInterval(() => {
    const slept = Date.now() - last > SLEPT_MS;
    last = Date.now();
    if (slept) run();
  }, TICK_MS);
  window.addEventListener("offline", run);
  window.addEventListener("online", run);
  return () => {
    clearInterval(tick);
    window.removeEventListener("offline", run);
    window.removeEventListener("online", run);
  };
};
