import { outageCause, type ServiceOutage } from "@nexul/client-core/episode";

import { formatClockTime } from "@/utils/TimeUtility";

// "Down since 10:42 · exit 137 · out of memory", the crashes after the first counted last.
export const outageText = (outage: ServiceOutage): string => [`Down since ${formatClockTime(outage.started_at)}`, outageCause(outage)].filter(Boolean).join(" · ");
