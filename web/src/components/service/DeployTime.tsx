import { daysAgo, formatRelativeTime as formatRelativeTimeCore } from "@/utils/TimeUtility";

// Extends the shared TimeUtility core with a months/years tail past 30 days.
export const formatRelativeTime = (ts: string): string => {
  const days = daysAgo(ts);
  if (Number.isNaN(days)) return ts;
  if (days < 30) return formatRelativeTimeCore(ts);
  const months = Math.floor(days / 30);
  if (months < 12) return `${months}mo ago`;
  return `${Math.floor(months / 12)}y ago`;
};
