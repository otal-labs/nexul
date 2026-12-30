import { useRouter } from "expo-router";
import { useCallback, type ReactNode } from "react";
import { Pressable, View } from "react-native";

import { Orbit } from "@/components/Orbit";
import { QueuedRunRow } from "@/components/plays/QueuedRunRow";
import { RunQuestionCard } from "@/components/plays/RunQuestionCard";
import { RunRow } from "@/components/plays/RunRow";
import { Skeleton } from "@/components/Skeleton";
import { ChevronRight } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useFetchWorkspaceQueued } from "@/hooks/PlayQueueHooks";
import { useNowRuns } from "@/hooks/TrailHooks";
import { useOpenRun } from "@/hooks/useOpenRun";
import { cn } from "@/lib/utils";
import type { PlayQueueItem, WorkspacePlay } from "@/models/Play";
import type { PlayRun } from "@/models/Trail";

const targetName = (run: PlayRun) => run.target_title || run.target_key || run.play_label;

// A question only the viewer can answer, answered where it stands; its head opens the run behind it.
const AskingRun = ({ run, inSheet, onOpen }: { run: PlayRun; inSheet: boolean; onOpen: (run: PlayRun) => void }) => (
  <View className={cn(inSheet ? "px-2 pb-2" : "rounded-xl bg-card px-4 pb-4 pt-1.5")}>
    <Pressable
      role="button"
      aria-label={`${run.play_label}, ${targetName(run)}`}
      accessibilityHint="Opens the run"
      onPress={() => onOpen(run)}
      className="min-h-11 flex-row items-center gap-2 active:opacity-60"
    >
      <Orbit size={20} live />
      <Text numberOfLines={1} className="min-w-0 shrink text-label font-semibold">
        {run.play_label}
      </Text>
      <Text numberOfLines={1} className="min-w-0 flex-1 text-row text-muted-foreground">
        {run.target_key || run.target_title}
      </Text>
      <Icon as={ChevronRight} className="size-4 text-faint" />
    </Pressable>
    <RunQuestionCard trail={run} bare />
  </View>
);

interface NowRunsProps {
  plays: WorkspacePlay[];
  // On the Now sheet a row closes the sheet before it opens, and its wells sit on the sheet's lighter ground.
  inSheet?: boolean;
  // Said where nothing runs and nothing waits.
  empty?: ReactNode;
}

// What agents do across the workspace now: the questions only the viewer can answer, what runs, then what waits its turn.
export const NowRuns = ({ plays, inSheet = false, empty }: NowRunsProps) => {
  const router = useRouter();
  const openRun = useOpenRun("more", inSheet);
  const { runs, isPending } = useNowRuns(plays);
  const queued = useFetchWorkspaceQueued(plays);
  const { data: me } = useFetchMe(true);
  const asking = runs.filter((run) => run.state === "waiting" && run.starter_id === me?.user.id && run.question && !run.question.answer);
  const others = runs.filter((run) => !asking.includes(run));
  const ground = inSheet ? "bg-popover-card" : "";
  const openTicket = useCallback(
    (item: PlayQueueItem) => {
      if (inSheet) router.back();
      router.push(`/board/ticket/${item.target_id}`, { withAnchor: true });
    },
    [router, inSheet],
  );
  return (
    <>
      {isPending && runs.length === 0 && <Skeleton message="Loading what runs now" rows={2} mark={20} sub />}
      {!isPending && runs.length === 0 && queued.length === 0 && empty}
      {asking.map((run) => (
        <AskingRun key={run.id} run={run} inSheet={inSheet} onOpen={openRun} />
      ))}
      {others.length > 0 && (
        <Well title="Running" trailing={String(others.length)} className={ground}>
          {others.map((run) => (
            <RunRow key={run.id} run={run} title={targetName(run)} context={run.play_label} onOpen={openRun} />
          ))}
        </Well>
      )}
      {queued.length > 0 && (
        <Well title="Queued" trailing={String(queued.length)} className={ground}>
          {queued.map((item) => (
            <QueuedRunRow key={item.id} item={item} title={item.play_label} onOpen={item.target_type === "ticket" ? openTicket : undefined} />
          ))}
        </Well>
      )}
    </>
  );
};
