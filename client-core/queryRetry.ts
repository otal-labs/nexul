const MAX_RETRIES = 3;

// A 4xx is the server's final answer; only network failures (no status) and 5xx are worth another attempt. A request
// the server held to its deadline isn't tried again unasked: a stalled handler stalls again, a whole deadline each time.
export const retryUnlessClientError = (failureCount: number, status: number | undefined, timedOut = false): boolean => {
  if (timedOut) return false;
  if (status !== undefined && status >= 400 && status < 500) return false;
  return failureCount < MAX_RETRIES;
};
