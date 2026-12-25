import { outageCause, type DegradedEpisode, type ServiceOutage } from "@nexul/client-core/episode";

import { formatClockTime } from "@/utils/TimeUtility";

// "Down since 10:42 · exit 137 · out of memory", the crashes after the first counted last.
export const outageText = (outage: ServiceOutage): string => [`Down since ${formatClockTime(outage.started_at)}`, outageCause(outage)].filter(Boolean).join(" · ");

// "Unhealthy since 10:42 · curl: (7) Failed to connect", the output only for a viewer who may read the stack's logs.
export const degradedText = (episode: DegradedEpisode): string => [`Unhealthy since ${formatClockTime(episode.started_at)}`, episode.output].filter(Boolean).join(" · ");
