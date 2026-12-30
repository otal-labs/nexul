import { isTrailActive, runDoing } from "@nexul/client-core/trail";

import { RunMark } from "@/components/plays/RunMark";
import { RelativeTime } from "@/components/RelativeTime";
import { Row } from "@/components/Row";
import { Text } from "@/components/ui/text";
import { useMemberNamer } from "@/hooks/PeopleHooks";
import { useFetchTargetRuns } from "@/hooks/TrailHooks";
import { useOpenRun } from "@/hooks/useOpenRun";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { cn } from "@/lib/utils";
import type { RunTab } from "@/models/Play";

interface ActiveRunLineProps {
  targetType: "ticket" | "doc";
  targetId: string;
  tab: RunTab;
  className?: string;
}

// Sits above the body: a run's save replaces it, so which play runs, who started it and since when belong beside the text.
// It reads the runs list the Plays section below already holds, and that list follows each run's frames, so it clears on its own.
export const ActiveRunLine = ({ targetType, targetId, tab, className }: ActiveRunLineProps) => {
  const open = useOpenRun(tab);
  const memberName = useMemberNamer(useCurrentWorkspaceId());
  const { data: runs } = useFetchTargetRuns(targetType, targetId);
  const run = runs?.find((r) => isTrailActive(r.state));
  if (!run) return null;
  const doing = runDoing(run.state, run.question, targetType);
  const starter = memberName(run.starter_id);
  return (
    <Row
      inset
      chevron
      lines={2}
      aria-label={`${run.play_label} ${doing}. Run started by ${starter}`}
      accessibilityHint="Opens the run"
      leading={<RunMark state={run.state} question={run.question} />}
      title={`${run.play_label} ${doing}`}
      sub={
        <Text numberOfLines={1} className="text-row text-muted-foreground">
          Run started by {starter} · <RelativeTime iso={run.started_at} />
        </Text>
      }
      onPress={() => open(run)}
      className={cn("rounded-xl bg-card", className)}
    />
  );
};
