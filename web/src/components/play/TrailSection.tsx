import { useState } from "react";

import { personLabel } from "@nexul/client-core/person";
import { trailSummary } from "@nexul/client-core/trail";

import { microheaderClass } from "@/components/Microheader";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { TrailDetail } from "@/components/play/TrailDetail";
import { formatUpdatedAgo } from "@/components/doc/docTime";
import { SetupRefusalLink } from "@/components/pairing/SetupRefusalLink";
import { TrailStateIcon } from "@/components/play/TrailStateIcon";
import { useFetchTrails, useLiveTrailActivity, useLiveTrailQuestion, useLiveTrailState } from "@/hooks/TrailHooks";
import { usePersonLookup } from "@/hooks/PeopleHooks";
import type { PlayType } from "@/models/Play";
import { SETUP_REQUIRED_REASON } from "@/models/Pairing";
import type { Trail } from "@/models/Trail";
import { cn } from "@/lib/utils";

interface TrailRowProps {
  workspaceId: string;
  trail: Trail;
  onOpen: (trailId: string) => void;
  /** "stacked" puts who and when under the summary, for a column too narrow to hold both on one line. */
  layout?: "inline" | "stacked";
}

// One hairline row per run: state, play, a one-line summary, who pressed it, and when.
const TrailRow = ({ workspaceId, trail, onOpen, layout = "inline" }: TrailRowProps) => {
  const state = useLiveTrailState(trail);
  const activity = useLiveTrailActivity(trail);
  const question = useLiveTrailQuestion(trail);
  const lookup = usePersonLookup(workspaceId);
  const lastStep = trail.activity[trail.activity.length - 1];
  const stacked = layout === "stacked";
  const summary = trailSummary(state, trail.last_error, activity ?? lastStep, question);

  return (
    <li>
      <button
        type="button"
        onClick={() => onOpen(trail.id)}
        className={cn(
          "flex w-full gap-2 px-2 py-1.5 text-left transition-colors duration-150 ease-standard hover:bg-accent pointer-coarse:min-h-12",
          stacked ? "items-start" : "items-center",
        )}
      >
        <TrailStateIcon state={state} className={cn(stacked && "mt-0.5")} />
        <span className={cn("flex min-w-0 flex-1 gap-2", stacked ? "flex-col gap-0.5" : "items-center")}>
          <span className={cn("min-w-0 truncate text-xs", !stacked && "flex-1")} title={`${trail.play_label} · ${summary}`}>
            <span className="font-medium">{trail.play_label}</span>
            <span className="text-muted-foreground"> · {summary}</span>
          </span>
          <span className={cn("font-mono text-xs text-muted-foreground", stacked ? "truncate" : "shrink-0")}>
            {personLabel(lookup(trail.starter_id))} · {formatUpdatedAgo(trail.started_at)}
          </span>
        </span>
      </button>
      {trail.failure_reason === SETUP_REQUIRED_REASON && (
        <div className="px-2 pb-1.5">
          <SetupRefusalLink computerId={trail.computer_id} />
        </div>
      )}
    </li>
  );
};

interface TrailSectionProps {
  workspaceId: string;
  targetType: PlayType;
  targetId: string;
  /** Said in place of the list once the trail loads empty. */
  emptyMessage?: string;
  /** Passed to each row; "stacked" suits a narrow column. */
  rowLayout?: "inline" | "stacked";
  className?: string;
}

// Renders nothing with zero trails unless given emptyMessage, so a doc nobody has run a play on shows no empty section.
export const TrailSection = ({ workspaceId, targetType, targetId, emptyMessage, rowLayout = "inline", className }: TrailSectionProps) => {
  const { data: trails, error } = useFetchTrails(targetType, targetId);
  const [openTrailId, setOpenTrailId] = useState<string | null>(null);

  const loadedEmpty = trails && trails.length === 0;
  if (!error && !trails) return null;
  if (!error && loadedEmpty && !emptyMessage) return null;

  return (
    <section className={cn("space-y-2 border-t border-border pt-6", className)}>
      <div className="flex h-5 items-center px-2">
        <h2 className={microheaderClass}>Trail</h2>
      </div>
      {error && <ErrorDisplay error={error} title="Couldn't load the trail." />}
      {loadedEmpty && <p className="px-2 text-xs text-muted-foreground">{emptyMessage}</p>}
      {trails && trails.length > 0 && (
        <ul className="flex flex-col">
          {trails.map((trail) => (
            <TrailRow key={trail.id} workspaceId={workspaceId} trail={trail} onOpen={setOpenTrailId} layout={rowLayout} />
          ))}
        </ul>
      )}
      <TrailDetail trailId={openTrailId} onClose={() => setOpenTrailId(null)} />
    </section>
  );
};
