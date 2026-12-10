import type { ServiceOutage } from "@/models/Stack";
import { formatClockTime } from "@/utils/TimeUtility";

// "exit 137 · out of memory · crashed 2 more times"; a kill with no exit seen yet says nothing about one.
export const outageCause = (outage: Pick<ServiceOutage, "exit_code" | "oom" | "restart_count">): string => {
  const parts: string[] = [];
  if (outage.exit_code !== 0) parts.push(`exit ${outage.exit_code}`);
  if (outage.oom) parts.push("out of memory");
  if (outage.restart_count > 0) parts.push(`crashed ${outage.restart_count} more ${outage.restart_count === 1 ? "time" : "times"}`);
  return parts.join(" · ");
};

// "Down since 10:42 · exit 137 · out of memory", the crashes after the first counted last.
export const outageText = (outage: ServiceOutage): string => [`Down since ${formatClockTime(outage.started_at)}`, outageCause(outage)].filter(Boolean).join(" · ");
