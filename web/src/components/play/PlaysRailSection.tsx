import { microheaderClass } from "@/components/Microheader";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { AutoPlaySignals } from "@/components/play/AutoPlaySignals";
import { HarnessReadinessNote } from "@/components/play/HarnessReadinessNote";
import { formatUpdatedAgo } from "@/components/doc/docTime";
import { PlayButton } from "@/components/play/PlayButton";
import { TrailStateIcon } from "@/components/play/TrailStateIcon";
import { useApplicableTicketPlays } from "@/hooks/PlayHooks";
import { useFetchPlayQueue } from "@/hooks/PlayQueueHooks";
import { useFetchTrails, useLiveTrailState } from "@/hooks/TrailHooks";
import { latestRunOf, type Trail } from "@/models/Trail";
import type { Ticket } from "@/models/Ticket";
import type { ListedPlay } from "@/models/Play";
import { cn } from "@/lib/utils";
import { hasAutoPlaySignals } from "@/utils/PlayQueueUtility";

interface PlayRailRowProps {
  play: ListedPlay;
  ticket: Ticket;
  /** The play's newest run on this ticket, if it has one. */
  lastRun: Trail | undefined;
}

// One line per play: its name, then how its last run on this ticket went and when.
const PlayRailRow = ({ play, ticket, lastRun }: PlayRailRowProps) => (
  <div className="flex min-w-0 items-center gap-2 pr-2">
    <PlayButton
      play={play}
      projectId={ticket.project_id}
      targetType="ticket"
      targetId={ticket.id}
      variant="ghost"
      className="min-w-0 flex-1"
      mainClassName="h-7 min-w-0 flex-1 justify-start gap-2 px-2! text-left text-xs font-normal"
    />
    {lastRun && <LastRun trail={lastRun} />}
  </div>
);

const LastRun = ({ trail }: { trail: Trail }) => {
  const state = useLiveTrailState(trail);
  return (
    <span className="flex shrink-0 items-center gap-1.5 font-mono text-xs text-muted-foreground tabular-nums">
      <TrailStateIcon state={state} className="size-3" />
      {formatUpdatedAgo(trail.started_at)}
    </span>
  );
};

interface PlaysRailSectionProps {
  ticket: Ticket;
}

// Plays are stage-bound, so the section appears when a play applies, the load failed, or an auto play waits or is paused.
export const PlaysRailSection = ({ ticket }: PlaysRailSectionProps) => {
  const { data: applicable = [], error } = useApplicableTicketPlays(ticket);
  const { data: queue } = useFetchPlayQueue("ticket", ticket.id);
  // Newest first, the same list the Trail section shows.
  const { data: trails } = useFetchTrails("ticket", ticket.id);
  const plays = applicable.filter((p) => p.can_run);
  const hasPlays = plays.length > 0;
  const failed = Boolean(error);
  const signals = hasAutoPlaySignals(queue);

  return (
    (hasPlays || failed || signals) && (
      <section className="space-y-0.5">
        <h2 className={cn(microheaderClass, "px-2 pb-1")}>Plays</h2>
        {failed && <ErrorDisplay error={error} title="Couldn't load plays." />}
        {hasPlays && <HarnessReadinessNote projectId={ticket.project_id} className="px-2 pb-1" />}
        {signals && <AutoPlaySignals targetType="ticket" targetId={ticket.id} developerId={ticket.developer_id} />}
        {hasPlays && (
          <div className="flex flex-col">
            {plays.map((play) => (
              <PlayRailRow key={play.id} play={play} ticket={ticket} lastRun={latestRunOf(trails, play.id)} />
            ))}
          </div>
        )}
      </section>
    )
  );
};
