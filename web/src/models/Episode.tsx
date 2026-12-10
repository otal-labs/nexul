import type { Deploy, ErrorRateEpisode, ServiceOutage } from "@/models/Stack";

// One thing that happened during an episode; id is the record it was read from (internal/deploy/episode.go).
export type EpisodeLineKind = "opened" | "acknowledged" | "recovered" | "suspect" | "deploy" | "ticket" | "comment" | "run" | "error" | "lesson" | "sent";

export interface EpisodeLine {
  at: string;
  kind: EpisodeLineKind;
  id: string;
  title: string;
  detail?: string;
  status?: string;
  actor_id?: string;
}

// Exactly one of outage and error_rate is set; ended_at is absent while the episode is open.
// A person on an open episode; live while it still holds the episode's repeat notices back, until `until`.
export interface Acknowledgement {
  by: string;
  at: string;
  until: string;
  live: boolean;
}

export interface Episode {
  kind: "outage" | "error_rate";
  acknowledged?: Acknowledgement;
  outage?: ServiceOutage & { stack_id: string; ended_at?: string };
  error_rate?: ErrorRateEpisode & { ended_at?: string };
}

export interface EpisodeTicket {
  id: string;
  key: string;
  title: string;
  done: boolean;
  created_at: string;
}

// GET /api/stacks/{id}/episodes/{episode_id}: one page of the timeline, newest first; before is the next page's cursor.
export interface EpisodeTimeline {
  episode: Episode;
  stack_id: string;
  stack_name: string;
  ticket?: EpisodeTicket;
  suspect?: Deploy;
  lines: EpisodeLine[];
  before?: string;
  partial: boolean;
  // Set only when the reader may open the episode's retrospective doc.
  retrospective_doc_id?: string;
}

export interface EpisodeRetrospective {
  doc_id: string;
  existing: boolean;
  left_out: number;
  message?: string;
}

export const episodeSpan = (episode: Episode): { startedAt: string; endedAt?: string | undefined } => {
  const record = episode.outage ?? episode.error_rate;
  return { startedAt: record?.started_at ?? "", endedAt: record?.ended_at };
};

export const episodeId = (episode: Episode): string => episode.outage?.id ?? episode.error_rate?.id ?? "";
