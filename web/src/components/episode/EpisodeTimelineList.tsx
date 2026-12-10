import type { LucideIcon } from "lucide-react";
import { BellIcon, BugIcon, HandIcon, CheckCircle2Icon, LightbulbIcon, MessageSquareIcon, PlayIcon, RocketIcon, TicketIcon, XCircleIcon } from "lucide-react";
import { Link } from "react-router";

import { Button } from "@/components/ui/button";
import { Microheader } from "@/components/Microheader";
import { useActorNamer } from "@/hooks/usePersonNamer";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { cn } from "@/lib/utils";
import { episodeSpan, type EpisodeLine, type EpisodeTimeline } from "@/models/Episode";
import { formatColumnTime, formatFullTime } from "@/utils/TimeUtility";

interface EpisodeTimelineListProps {
  timeline: EpisodeTimeline;
  pages: EpisodeTimeline[];
  hasOlder: boolean;
  loadingOlder: boolean;
  onOlder: () => void;
}

// Status keeps its own hue; every other kind is a quiet icon, so the red and green lines are the ones the eye finds.
const statusTone: Record<string, string> = {
  healthy: "text-success",
  done: "text-success",
  sent: "text-success",
  failed: "text-destructive",
  running: "text-info",
  starting: "text-info",
  pending: "text-warning",
  waiting: "text-warning",
};

const icons: Record<EpisodeLine["kind"], LucideIcon> = {
  opened: XCircleIcon,
  acknowledged: HandIcon,
  recovered: CheckCircle2Icon,
  suspect: RocketIcon,
  deploy: RocketIcon,
  ticket: TicketIcon,
  comment: MessageSquareIcon,
  run: PlayIcon,
  error: BugIcon,
  lesson: LightbulbIcon,
  sent: BellIcon,
};

const iconTone = (line: EpisodeLine): string => {
  if (line.kind === "opened") return "text-destructive";
  if (line.kind === "recovered") return "text-success";
  if (line.kind === "deploy" || line.kind === "suspect") return statusTone[line.status ?? ""] ?? "text-muted-foreground";
  return "text-muted-foreground";
};

const sentEvents: Record<string, string> = { service_down: "a service down", error_rate: "the error rate", deploy_failed: "a failed deploy" };
const destinationKinds: Record<string, string> = { slack: "Slack", discord: "Discord", webhook: "a webhook" };
// A send's own outcome, worded apart from the event's, so "a failed deploy" is never followed by a bare "failed".
const sendOutcomes: Record<string, string> = { sent: "delivered", failed: "not delivered", pending: "sending", skipped: "skipped" };

// The line's sentence: what it is first, its own words after.
const lineText = (line: EpisodeLine, name: (id: string | undefined) => string | undefined): { lead: string; body?: string | undefined } => {
  const ref = line.title || line.detail?.slice(0, 7) || line.id.slice(0, 8);
  switch (line.kind) {
    case "suspect":
      return { lead: "Last deploy before it", body: ref };
    case "deploy":
      return { lead: `Deploy ${line.status ?? ""}`.trim(), body: ref };
    case "ticket":
      return { lead: `Ticket ${line.detail ?? ""} filed`.trim(), body: line.title };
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

const Row = ({ line, timeline }: { line: EpisodeLine; timeline: EpisodeTimeline }) => {
  const wsPath = useWorkspacePath();
  const name = useActorNamer();
  const Icon = icons[line.kind];
  const { lead, body } = lineText(line, name);
  const deployPath = (line.kind === "deploy" || line.kind === "suspect") && wsPath(`/stacks/${timeline.stack_id}/deploys/${line.id}`);
  const ticketPath = (line.kind === "ticket" || line.kind === "comment") && timeline.ticket && wsPath(`/tickets/${timeline.ticket.id}`);
  const errorsPath = line.kind === "error" && wsPath(`/stacks/${timeline.stack_id}/errors`);
  const to = deployPath || ticketPath || errorsPath || undefined;
  const content = (
    <>
      <span className="font-medium text-foreground">{lead}</span>
      {body && <span className={cn("ml-2 text-muted-foreground", line.kind !== "comment" && "font-mono text-xs")}>{body}</span>}
      {line.kind === "error" && line.detail && <span className="ml-2 font-mono text-xs text-muted-foreground">{line.detail}</span>}
    </>
  );
  return (
    <li className="grid grid-cols-[6.5rem_1rem_minmax(0,1fr)] items-baseline gap-x-3 py-1.5">
      <time dateTime={line.at} title={formatFullTime(line.at)} className="font-mono text-xs text-muted-foreground tabular-nums whitespace-pre">
        {formatColumnTime(line.at)}
      </time>
      <Icon className={cn("size-3.5 translate-y-0.5 self-start", iconTone(line))} aria-hidden />
      <p className="min-w-0 text-sm wrap-anywhere">
        {to && (
          <Link to={to} className="hover:underline hover:underline-offset-2">
            {content}
          </Link>
        )}
        {!to && content}
      </p>
    </li>
  );
};

export const EpisodeTimelineList = ({ timeline, pages, hasOlder, loadingOlder, onOlder }: EpisodeTimelineListProps) => {
  const lines = pages.flatMap((p) => p.lines);
  const quiet = !episodeSpan(timeline.episode).endedAt && lines.every((l) => l.kind === "opened" || l.kind === "suspect");
  return (
    <section aria-labelledby="episode-timeline" className="pt-8">
      <Microheader id="episode-timeline">Timeline</Microheader>
      <ol className="mt-3 divide-y divide-border/60">
        {lines.map((line) => (
          <Row key={`${line.kind}/${line.id}`} line={line} timeline={timeline} />
        ))}
      </ol>
      {quiet && <p className="mt-3 text-sm text-muted-foreground">Nothing else yet. Deploys, runs, ticket comments and notices show up here as they happen.</p>}
      {hasOlder && (
        <Button variant="outline" size="sm" className="mt-4" onClick={onOlder} disabled={loadingOlder}>
          {loadingOlder ? "Loading…" : "Show older"}
        </Button>
      )}
    </section>
  );
};
