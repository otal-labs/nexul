import type { PlayRunHealth } from "@nexul/client-core/plays";
import { RUN_STATS_RULE, runWindowFigures, type PlayRunWindow } from "@nexul/client-core/playRunStats";

import { ComposerSection } from "@/components/autoplay/ComposerControls";
import { useFetchPlayRunStats } from "@/hooks/TrailHooks";
import type { Play } from "@/models/Play";

const RunWindowLine = ({ window }: { window: PlayRunWindow }) => (
  <p className="text-xs text-muted-foreground [overflow-wrap:anywhere]">
    <span className="font-mono">{window.days} days</span>
    {runWindowFigures(window).map((figure) => (
      <span key={figure.label}>
        {" · "}
        {figure.leads && `${figure.label} `}
        <span className="font-mono text-foreground tabular-nums">{figure.value}</span>
        {!figure.leads && ` ${figure.label}`}
      </span>
    ))}
  </p>
);

// How the play's runs went over a week and a month, from the runs the reader may open.
export const PlayRunStatsSection = ({ play }: { play: Play & Partial<PlayRunHealth> }) => {
  const { data } = useFetchPlayRunStats(play.workspace_id, play.id);
  // The play's row counts every run that started, so the ones left out here are said rather than left to puzzle over.
  const unreached = data ? (play.runs_7d ?? 0) - data.week.runs : 0;

  return (
    <ComposerSection title="Runs">
      {data && <RunWindowLine window={data.week} />}
      {data && <RunWindowLine window={data.month} />}
      {unreached > 0 && <p className="text-xs text-muted-foreground">{`${unreached} more ${unreached === 1 ? "run" : "runs"} started in the last 7 days and reached no computer`}</p>}
      <p className="text-xs text-muted-foreground">{RUN_STATS_RULE}</p>
    </ComposerSection>
  );
};
