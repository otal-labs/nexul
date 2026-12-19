import { useRouter } from "expo-router";
import ChevronRight from "lucide-react-native/icons/chevron-right";
import { Pressable, View } from "react-native";
import { useCSSVariable } from "uniwind";

import { personLabel } from "@nexul/client-core/person";
import { isTrailActive } from "@nexul/client-core/trail";

import { RunStateDot } from "@/components/plays/RunStateDot";
import { RelativeTime } from "@/components/RelativeTime";
import { Text } from "@/components/ui/text";
import { usePersonLookup } from "@/hooks/PeopleHooks";
import { useFetchTargetRuns } from "@/hooks/TrailHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { cn } from "@/lib/utils";
import { runRoute, type RunTab } from "@/models/Play";

interface ActiveRunLineProps {
  targetType: "ticket" | "doc";
  targetId: string;
  tab: RunTab;
  className?: string;
}

// Sits above the body: a run's save replaces it, so which play runs, who started it and since when belong beside the text.
// It reads the runs list the Plays section below already holds, and that list follows each run's frames, so it clears on its own.
export const ActiveRunLine = ({ targetType, targetId, tab, className }: ActiveRunLineProps) => {
  const router = useRouter();
  const [muted] = useCSSVariable(["--color-muted-foreground"]);
  const person = usePersonLookup(useCurrentWorkspaceId());
  const { data: runs } = useFetchTargetRuns(targetType, targetId);
  const run = runs?.find((r) => isTrailActive(r.state));
  if (!run) return null;
  const doing = run.state === "waiting" ? "is waiting for an answer" : `is working on this ${targetType}`;
  const starter = personLabel(person(run.starter_id));
  return (
    <Pressable
      role="button"
      aria-label={`${run.play_label} ${doing}. Run started by ${starter}`}
      accessibilityHint="Opens the run"
      onPress={() => router.push(runRoute(tab, run.id))}
      className={cn("min-h-14 flex-row items-center gap-3 rounded-xl border border-border bg-card px-4 py-2.5 active:bg-accent", className)}
    >
      <RunStateDot state={run.state} />
      <View className="min-w-0 flex-1 gap-0.5">
        <Text className="text-body font-medium">
          {run.play_label} {doing}
        </Text>
        <Text className="text-row text-muted-foreground">
          Run started by {starter} · <RelativeTime iso={run.started_at} />
        </Text>
      </View>
      <ChevronRight size={16} color={String(muted)} />
    </Pressable>
  );
};
