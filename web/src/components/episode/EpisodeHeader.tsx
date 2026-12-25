import { EyeOffIcon, FileTextIcon, HandIcon, NotebookPenIcon } from "lucide-react";
import { Link, useNavigate } from "react-router";

import { elapsedShort } from "@nexul/client-core/duration";
import { episodeCause, episodeEnd, episodeId, episodeSpan, episodeTitle, type Episode } from "@nexul/client-core/episode";

import { ActionButton } from "@/components/action/ActionButton";
import { PageHeader } from "@/components/PageHeader";
import { PlayButton } from "@/components/play/PlayButton";
import { Button } from "@/components/ui/button";
import type { Crumb } from "@/components/PageBreadcrumb";
import { HeroCell, HeroDetail, HeroLine } from "@/components/stack/StackHeroCells";
import { useAcknowledgeEpisode, useWriteRetrospective } from "@/hooks/EpisodeHooks";
import { useRetrospectivePlay } from "@/hooks/PlayHooks";
import { useProjectCrumb, useWorkspaceCrumb } from "@/hooks/useCrumbs";
import { useNow } from "@/hooks/useNow";
import { useActorNamer } from "@/hooks/usePersonNamer";
import { useFetchStack } from "@/hooks/StackHooks";
import { useStackActions } from "@/hooks/useStackActions";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { cn } from "@/lib/utils";
import type { EpisodeTimeline } from "@/models/Episode";
import { deployCommit, type StackWithBranches } from "@/models/Stack";
import { formatClockTime, formatColumnTime } from "@/utils/TimeUtility";

interface EpisodeHeaderProps {
  timeline: EpisodeTimeline;
}

const linkClass = "hover:underline hover:underline-offset-2";

const State = ({ episode }: { episode: Episode }) => {
  const { startedAt, endedAt } = episodeSpan(episode);
  const name = useActorNamer();
  const ack = episode.acknowledged?.live ? episode.acknowledged : undefined;
  const now = useNow(!endedAt);
  const lasted = elapsedShort(startedAt, endedAt ? Date.parse(endedAt) : now);
  return (
    <HeroCell label="State">
      <HeroLine dot={endedAt ? "bg-success" : episode.degraded ? "bg-warning-mark" : "bg-destructive"}>{endedAt ? `${episodeEnd(episode)} after ${lasted}` : `Open for ${lasted}`}</HeroLine>
      <HeroDetail indent>{endedAt ? `${formatColumnTime(startedAt)} – ${formatColumnTime(endedAt)}` : `since ${formatColumnTime(startedAt)}`}</HeroDetail>
      {ack && <HeroDetail indent>{`acknowledged by ${name(ack.by) ?? "someone"}, quiet until ${formatClockTime(ack.until)}`}</HeroDetail>}
    </HeroCell>
  );
};

const Ticket = ({ timeline }: { timeline: EpisodeTimeline }) => {
  const wsPath = useWorkspacePath();
  const ticket = timeline.ticket;
  return (
    <HeroCell label="Ticket">
      {!ticket && <HeroLine>None</HeroLine>}
      {!ticket && <HeroDetail>{timeline.episode.degraded ? "an unhealthy service opens none" : "no crash ticket you can open"}</HeroDetail>}
      {ticket && (
        <HeroLine dot={ticket.done ? "bg-success" : "bg-info"}>
          <Link to={wsPath(`/tickets/${ticket.id}`)} className={linkClass}>
            <span className="font-mono">{ticket.key}</span> {ticket.title}
          </Link>
        </HeroLine>
      )}
      {ticket && <HeroDetail indent>{ticket.done ? "done" : "open"}</HeroDetail>}
    </HeroCell>
  );
};

const suspectBlank = (canOpenStack: boolean | undefined, deploysHidden: boolean | undefined): string => {
  if (deploysHidden) return "Hidden";
  if (canOpenStack === undefined) return "—";
  return canOpenStack ? "None live" : "Hidden";
};

// The suspect is the deploy live when it began; a reader who can't open the stack or its deploys sees why it's blank.
const Suspect = ({ timeline, canOpenStack }: { timeline: EpisodeTimeline; canOpenStack: boolean | undefined }) => {
  const wsPath = useWorkspacePath();
  const deploy = timeline.suspect;
  const commit = deploy ? deployCommit(deploy).slice(0, 7) : "";
  return (
    <HeroCell label="Deploy before it">
      {!deploy && <HeroLine>{suspectBlank(canOpenStack, timeline.deploys_hidden)}</HeroLine>}
      {deploy && (
        <HeroLine dot="bg-muted-foreground">
          <Link to={wsPath(`/stacks/${timeline.stack_id}/deploys/${deploy.id}`)} className={cn("font-mono", linkClass)}>
            {deploy.ref || commit || deploy.id.slice(0, 8)}
          </Link>
        </HeroLine>
      )}
      {deploy && <HeroDetail indent>{[commit && deploy.ref ? commit : "", `live ${formatColumnTime(deploy.updated_at)}`].filter(Boolean).join(" · ")}</HeroDetail>}
    </HeroCell>
  );
};

// Acknowledging holds the episode's repeat notices back for 30 minutes; while it holds, the button withdraws it.
const AckButton = ({ timeline, stack }: { timeline: EpisodeTimeline; stack: StackWithBranches }) => {
  const answer = useStackActions(stack);
  const ack = useAcknowledgeEpisode(timeline.stack_id, episodeId(timeline.episode));
  const live = !!timeline.episode.acknowledged?.live;
  return (
    <ActionButton
      permission="stacks:write"
      projectId={stack.project_id || undefined}
      answer={timeline.paged_you ? { allowed: true, source: { sentence: "" } } : answer("stacks:write")}
      verb="acknowledge this episode"
      size="sm"
      variant={live ? "outline" : "default"}
      icon={HandIcon}
      disabled={ack.isPending}
      onClick={() => ack.mutate(!live)}
    >
      {live ? "Withdraw acknowledgement" : "Acknowledge"}
    </ActionButton>
  );
};

// A resolved episode's retrospective: open it when the reader may, and draft its narrative, else write it into a new doc
// and go there.
const RetrospectiveButton = ({ timeline, projectId }: { timeline: EpisodeTimeline; projectId: string }) => {
  const wsPath = useWorkspacePath();
  const navigate = useNavigate();
  const write = useWriteRetrospective(timeline.stack_id, episodeId(timeline.episode));
  const play = useRetrospectivePlay(projectId);
  if (timeline.retrospective_doc_id) {
    return (
      <>
        {play && <PlayButton play={play} projectId={projectId} targetType="doc" targetId={timeline.retrospective_doc_id} label="Draft narrative" />}
        <Button variant="outline" size="sm" asChild>
          <Link to={wsPath(`/docs/${timeline.retrospective_doc_id}`)}>
            <FileTextIcon />
            Open retrospective
          </Link>
        </Button>
      </>
    );
  }
  return (
    <ActionButton
      permission="docs:write"
      projectId={projectId}
      verb="write a retrospective"
      variant="outline"
      size="sm"
      icon={NotebookPenIcon}
      loading={write.isPending}
      onClick={() => write.mutate(undefined, { onSuccess: (retro) => navigate(wsPath(`/docs/${retro.doc_id}`)) })}
    >
      Write retrospective
    </ActionButton>
  );
};

export const EpisodeHeader = ({ timeline }: EpisodeHeaderProps) => {
  const wsPath = useWorkspacePath();
  const { data: stack, isError } = useFetchStack(timeline.stack_id);
  const canOpenStack = stack ? true : isError ? false : undefined;
  const workspaceCrumb = useWorkspaceCrumb();
  const projectCrumb = useProjectCrumb(stack?.project_id || undefined);
  const { endedAt } = episodeSpan(timeline.episode);
  const crumbs: Crumb[] = [workspaceCrumb, ...(projectCrumb ? [projectCrumb] : []), ...(stack ? [{ label: stack.name, to: wsPath(`/stacks/${stack.id}`) }] : [])];

  return (
    <>
      <PageHeader
        crumbs={crumbs}
        title={episodeTitle(timeline.episode, !endedAt)}
        actions={
          stack &&
          (endedAt ? stack.project_id && <RetrospectiveButton timeline={timeline} projectId={stack.project_id} /> : !timeline.episode.degraded && <AckButton timeline={timeline} stack={stack} />)
        }
        meta={
          <>
            <span className="font-mono text-xs">{timeline.stack_name}</span>
            <span className="font-mono text-xs wrap-anywhere">{episodeCause(timeline.episode)}</span>
          </>
        }
      />
      <div className="@container pt-6">
        <section aria-label="Episode" className="grid grid-cols-1 gap-x-6 gap-y-5 rounded-lg bg-surface-2 px-5 py-4 ring-1 ring-border @xl:grid-cols-3">
          <State episode={timeline.episode} />
          <Ticket timeline={timeline} />
          <Suspect timeline={timeline} canOpenStack={canOpenStack} />
        </section>
      </div>
      {timeline.partial && (
        <p className="mt-3 flex items-center gap-1.5 text-xs text-muted-foreground">
          <EyeOffIcon className="size-3.5 shrink-0" aria-hidden />
          {timeline.deploys_hidden && canOpenStack
            ? "You can't read this stack's deploys, so they aren't shown."
            : "Some of this episode is in places you can't open, so it isn't shown."}
        </p>
      )}
    </>
  );
};
