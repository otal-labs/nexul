import { formatRelativeTime } from "@/lib/time";
import { useClockStore } from "@/stores/clockStore";

// The one way a screen shows an age: it re-renders on the app-wide minute tick, so it never freezes at first render.
export const RelativeTime = ({ iso }: { iso: string }) => formatRelativeTime(iso, useClockStore((s) => s.now));

// The same age in a sentence: "5m ago", "just now".
export const TimeAgo = ({ iso }: { iso: string }) => {
  const since = formatRelativeTime(iso, useClockStore((s) => s.now));
  return since === "now" ? "just now" : `${since} ago`;
};
