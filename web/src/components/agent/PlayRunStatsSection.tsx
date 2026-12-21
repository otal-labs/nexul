import { runWindowFigures, type PlayRunWindow } from "@nexul/client-core/playRunStats";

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
export const PlayRunStatsSection = ({ play }: { play: Play }) => {
  const { data } = useFetchPlayRunStats(play.workspace_id, play.id);

  return (
    <ComposerSection title="Runs">
      {data && <RunWindowLine window={data.week} />}
      {data && <RunWindowLine window={data.month} />}
      <p className="text-xs text-muted-foreground">Succeeded means it ended done and the play didn't run on the same target again within a day, scheduled and doc-change runs aside. A run counts once a day has passed since it ended.</p>
    </ComposerSection>
  );
};
