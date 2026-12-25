import { formatShare } from "@nexul/client-core/share";

// A service that is down: its container crashed or was killed for memory and has not stayed up since (internal/deploy/outage.go).
export interface ServiceOutage {
  id: string;
  service: string;
  container: string;
  started_at: string;
  // 0 while only an out-of-memory kill has been seen.
  exit_code: number;
  oom: boolean;
  // Crashes after the first.
  restart_count: number;
}

// A stretch of a stack answering too many requests with 5xx; peak, requests and errors are those of the worst window.
export interface ErrorRateEpisode {
  id: string;
  stack_id: string;
  started_at: string;
  peak_percent: number;
  requests: number;
  errors: number;
  limit_percent: number;
  window_minutes: number;
  min_requests: number;
}

// A container that runs while its healthcheck fails, for two minutes or more (internal/deploy/degraded.go).
export interface DegradedEpisode {
  id: string;
  service: string;
  container: string;
  started_at: string;
  // The start of what the healthcheck last printed, for a viewer with stacks:logs.
  output?: string;
  ended_at?: string;
  ended_by?: "healthy" | "stopped" | "crashed" | "replaced";
}

// One thing that happened during an episode; id is the record it was read from (internal/deploy/episode.go).
export type EpisodeLineKind = "opened" | "paged" | "acknowledged" | "recovered" | "ended" | "suspect" | "deploy" | "ticket" | "comment" | "run" | "error" | "lesson" | "sent";

export interface EpisodeLine {
  at: string;
  kind: EpisodeLineKind;
  id: string;
  title: string;
  detail?: string;
  status?: string;
  actor_id?: string;
}

// A person on an open episode; live while it still holds the episode's repeat notices back, until `until`.
export interface Acknowledgement {
  by: string;
  at: string;
  until: string;
  live: boolean;
}

// Exactly one of outage, error_rate and degraded is set; ended_at is absent while the episode is open.
export interface Episode {
  kind: "outage" | "error_rate" | "degraded";
  acknowledged?: Acknowledgement;
  outage?: ServiceOutage & { stack_id: string; ended_at?: string };
  error_rate?: ErrorRateEpisode & { ended_at?: string };
  degraded?: DegradedEpisode;
}

export interface EpisodeTicket {
  id: string;
  key: string;
  title: string;
  done: boolean;
  created_at: string;
}

// GET /api/stacks/{id}/episodes/{episode_id}: one page of the timeline, newest first; before is the next page's cursor.
// D is the app's own deploy shape, which the suspect deploy is.
export interface EpisodeTimelineOf<D> {
  episode: Episode;
  stack_id: string;
  stack_name: string;
  ticket?: EpisodeTicket;
  suspect?: D;
  lines: EpisodeLine[];
  before?: string;
  partial: boolean;
  // The reader may not read the stack's deploys, said whether or not there are any.
  deploys_hidden?: boolean;
  // The episode's last on-call page went to the viewer, who may acknowledge it without stacks:write.
  paged_you?: boolean;
  // Set only when the reader may open the episode's retrospective doc.
  retrospective_doc_id?: string;
}

// POST /api/stacks/{id}/episodes/{episode_id}/retrospective: the doc it is in; existing says it was written before.
export interface EpisodeRetrospective {
  doc_id: string;
  existing: boolean;
  left_out: number;
  message?: string;
}

export const episodeSpan = (episode: Episode): { startedAt: string; endedAt?: string | undefined } => {
  const record = episode.outage ?? episode.degraded ?? episode.error_rate;
  return { startedAt: record?.started_at ?? "", endedAt: record?.ended_at };
};

// A deploy changes an open episode's page when a listed one's status moves, or one started during it is not listed
// yet; log batches change neither, and a deploy started before the episode is never listed (EpisodeDeploys).
export const deployMovesEpisode = (
  pages: { episode: Episode; lines: EpisodeLine[] }[] | undefined,
  frame: { id: string; status: string; created_at?: string | undefined },
): boolean => {
  const first = pages?.[0];
  if (!first) return false;
  const { startedAt, endedAt } = episodeSpan(first.episode);
  if (endedAt) return false;
  const shown = pages.flatMap((p) => p.lines).find((l) => l.kind === "deploy" && l.id === frame.id);
  if (shown) return shown.status !== frame.status;
  return !!frame.created_at && Date.parse(frame.created_at) >= Date.parse(startedAt);
};

export const episodeId = (episode: Episode): string => episode.outage?.id ?? episode.degraded?.id ?? episode.error_rate?.id ?? "";

// How an episode that is over reads: a degraded one ends in other ways than by recovering.
export const episodeEnd = (episode: Episode): string => (episode.degraded && episode.degraded.ended_by !== "healthy" ? "Over" : "Recovered");

// "exit 137 · out of memory · crashed 2 more times"; a kill with no exit seen yet says nothing about one.
export const outageCause = (outage: Pick<ServiceOutage, "exit_code" | "oom" | "restart_count">): string => {
  const parts: string[] = [];
  if (outage.exit_code !== 0) parts.push(`exit ${outage.exit_code}`);
  if (outage.oom) parts.push("out of memory");
  if (outage.restart_count > 0) parts.push(`crashed ${outage.restart_count} more ${outage.restart_count === 1 ? "time" : "times"}`);
  return parts.join(" · ");
};

// "web is down" while open, "web was down" after; an error-rate episode names the limit it crossed.
export const episodeTitle = (episode: Episode, open: boolean): string => {
  if (episode.outage) return `${episode.outage.service} ${open ? "is" : "was"} down`;
  if (episode.degraded) return `${episode.degraded.service} ${open ? "is" : "was"} unhealthy`;
  return `5xx ${open ? "over" : "went over"} ${formatShare((episode.error_rate?.limit_percent ?? 0) / 100)}`;
};

// What broke, in the words the stack page's own outage line and Health cell use.
export const episodeCause = (episode: Episode): string => {
  if (episode.outage) return outageCause(episode.outage);
  if (episode.degraded) return episode.degraded.output ?? "";
  const rate = episode.error_rate;
  if (!rate) return "";
  return `worst ${formatShare(rate.peak_percent / 100)} · ${rate.errors.toLocaleString()} of ${rate.requests.toLocaleString()} over ${rate.window_minutes} min`;
};

const sentEvents: Record<string, string> = { service_down: "a service down", error_rate: "the error rate", deploy_failed: "a failed deploy" };
const destinationKinds: Record<string, string> = { slack: "Slack", discord: "Discord", webhook: "a webhook" };
// A send's own outcome, worded apart from the event's, so "a failed deploy" is never followed by a bare "failed".
const sendOutcomes: Record<string, string> = { sent: "delivered", failed: "not delivered", pending: "sending", skipped: "skipped" };

// The line's sentence: what it is first, its own words after.
export const episodeLineText = (line: EpisodeLine, name: (id: string | undefined) => string | undefined): { lead: string; body?: string | undefined } => {
  const ref = line.title || line.detail?.slice(0, 7) || line.id.slice(0, 8);
  switch (line.kind) {
    case "suspect":
      return { lead: "Last deploy before it", body: ref };
    case "deploy":
      return { lead: `Deploy ${line.status ?? ""}`.trim(), body: ref };
    case "ticket":
      return { lead: `Ticket ${line.detail ?? ""} filed`.trim(), body: line.title };
    case "paged":
      return { lead: `${name(line.actor_id) ?? "Someone"} was paged${line.status && line.status !== "1" ? `, the last of ${line.status} pages` : ""}` };
    case "acknowledged":
      return { lead: `${name(line.actor_id) ?? "Someone"} acknowledged it` };
    case "comment":
      return { lead: line.status === "system" ? "Nexul" : (name(line.actor_id) ?? "Comment"), body: line.title.replaceAll("`", "") };
    case "run":
      return { lead: `${line.title} run`, body: line.status };
    case "error":
      return { lead: "New error", body: line.title };
    case "lesson":
      return { lead: `Lesson proposed (${line.status ?? "open"})`, body: line.title };
    case "sent":
      return { lead: `Told ${destinationKinds[line.detail ?? ""] ?? "a destination"} about ${sentEvents[line.title] ?? line.title}`, body: sendOutcomes[line.status ?? ""] ?? line.status };
    default:
      return { lead: line.title, body: line.detail };
  }
};

// An open episode with nothing on it but its opening and the deploy before it.
export const episodeQuiet = (episode: Episode, lines: EpisodeLine[]): boolean =>
  !episodeSpan(episode).endedAt && lines.every((l) => l.kind === "opened" || l.kind === "suspect");
