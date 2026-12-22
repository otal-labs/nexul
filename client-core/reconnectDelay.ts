export const MAX_RECONNECT_MS = 30_000;
const BASE_MS = 500;
const MIN_MS = 250;

// How long a dropped socket waits before its next try. Anywhere in the whole wait, not a little past its end: after an
// outage every open tab and phone is at the longest wait, and would come back within the same second.
export const reconnectDelay = (attempt: number): number =>
  MIN_MS + Math.random() * (Math.min(MAX_RECONNECT_MS, BASE_MS * 2 ** attempt) - MIN_MS);
