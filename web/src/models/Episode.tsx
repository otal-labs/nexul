import type { EpisodeTimelineOf } from "@nexul/client-core/episode";

import type { Deploy } from "@/models/Stack";

export type EpisodeTimeline = EpisodeTimelineOf<Deploy>;

export interface EpisodeRetrospective {
  doc_id: string;
  existing: boolean;
  left_out: number;
  message?: string;
}
