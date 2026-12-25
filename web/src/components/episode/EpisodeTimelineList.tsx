import type { LucideIcon } from "lucide-react";
import { BellIcon, BugIcon, HandIcon, CheckCircle2Icon, CircleStopIcon, LightbulbIcon, MessageSquareIcon, PlayIcon, RocketIcon, SirenIcon, TicketIcon, XCircleIcon } from "lucide-react";
import { Link } from "react-router";

import { episodeLineText, episodeQuiet, type Episode, type EpisodeLine, type EpisodeLineKind } from "@nexul/client-core/episode";

import { Button } from "@/components/ui/button";
import { Microheader } from "@/components/Microheader";
import { useActorNamer } from "@/hooks/usePersonNamer";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { cn } from "@/lib/utils";
import type { EpisodeTimeline } from "@/models/Episode";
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

const icons: Record<EpisodeLineKind, LucideIcon> = {
  opened: XCircleIcon,
  paged: SirenIcon,
  acknowledged: HandIcon,
  recovered: CheckCircle2Icon,
  ended: CircleStopIcon,
  suspect: RocketIcon,
  deploy: RocketIcon,
  ticket: TicketIcon,
  comment: MessageSquareIcon,
  run: PlayIcon,
  error: BugIcon,
  lesson: LightbulbIcon,
  sent: BellIcon,
};

const iconTone = (line: EpisodeLine, episode: Episode): string => {
  if (line.kind === "opened") return episode.degraded ? "text-warning-mark" : "text-destructive";
  if (line.kind === "recovered") return "text-success";
  if (line.kind === "deploy" || line.kind === "suspect") return statusTone[line.status ?? ""] ?? "text-muted-foreground";
  return "text-muted-foreground";
};

const Row = ({ line, timeline }: { line: EpisodeLine; timeline: EpisodeTimeline }) => {
  const wsPath = useWorkspacePath();
  const name = useActorNamer();
  const Icon = icons[line.kind];
  const { lead, body } = episodeLineText(line, name);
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
      <Icon className={cn("size-3.5 translate-y-0.5 self-start", iconTone(line, timeline.episode))} aria-hidden />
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
  const quiet = episodeQuiet(timeline.episode, lines);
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
