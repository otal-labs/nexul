import { KEPT_FROM_EARLIER, keptFromEarlier, runOutcomeWords, runStart, stepTiming, type AutomationRun, type AutomationRunStep } from "@nexul/client-core/automationRun";
import { formatDurationMs } from "@nexul/client-core/duration";
import { useLocalSearchParams } from "expo-router";
import { View } from "react-native";

import { outcomeMark } from "@/components/automations/automationMarks";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { FactRow } from "@/components/FactRow";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenFill, ScreenScroll, useScreenSpace } from "@/components/screen/Screen";
import { RecordSkeleton } from "@/components/Skeleton";
import { RefreshList } from "@/components/RefreshList";
import { Well } from "@/components/Well";
import { CircleCheck, CircleX } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useFetchAutomationRun } from "@/hooks/AutomationHooks";
import { useMemberNamer } from "@/hooks/PeopleHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { formatCalendarTime } from "@/lib/time";
import { cn } from "@/lib/utils";
import { useClockStore } from "@/stores/clockStore";

// One durable step in the order it started, its tries and time under its name so a long name never wraps mid-word at large text.
const StepRow = ({ step, runId }: { step: AutomationRunStep; runId: string }) => {
  const done = step.status === "done";
  const kept = keptFromEarlier(step, runId);
  return (
    <View
      accessible
      aria-label={[step.name, done ? "Done" : "Failed", step.error, stepTiming(step), kept && KEPT_FROM_EARLIER].filter(Boolean).join(", ")}
      className="flex-row items-start gap-3 px-4 py-2"
    >
      <Icon as={done ? CircleCheck : CircleX} className={cn("mt-px size-[18px]", done ? "text-success" : "text-destructive")} />
      <View className="min-w-0 flex-1 gap-0.5">
        <Text className="text-body font-medium pr-0.5 tracking-[-0.2px]">{step.name}</Text>
        <Text className="text-row tabular-nums text-muted-foreground">{stepTiming(step)}</Text>
        {step.error && <Text className="font-mono text-row text-destructive">{step.error}</Text>}
        {kept && <Text className="text-row text-muted-foreground">{KEPT_FROM_EARLIER}</Text>}
      </View>
    </View>
  );
};

// Who ran it by hand, and the values they gave.
const StarterCard = ({ startedBy, inputs }: { startedBy: string; inputs: AutomationRun["inputs"] }) => {
  const nameOf = useMemberNamer(useCurrentWorkspaceId());
  return (
    <Well title="Started by hand" className="mx-4">
      <FactRow label="By">
        <Text className="text-right text-label">{nameOf(startedBy)}</Text>
      </FactRow>
      {Object.entries(inputs ?? {}).map(([name, value]) => (
        <FactRow key={name} label={name}>
          <Text selectable className="shrink text-right text-label">
            {String(value)}
          </Text>
        </FactRow>
      ))}
    </Well>
  );
};

const RunBody = ({ run, refreshing, onRefresh }: { run: AutomationRun; refreshing: boolean; onRefresh: () => void }) => {
  const now = useClockStore((s) => s.now);
  const { top } = useScreenSpace();
  const mark = outcomeMark[run.outcome];
  const steps = run.steps ?? [];
  return (
    <ScreenScroll refreshControl={<RefreshList refreshing={refreshing} onRefresh={onRefresh} progressViewOffset={top} />}>
      <RecordTitle
        eyebrow={runStart(run)}
        title={runOutcomeWords[run.outcome].word}
        meta={`${formatDurationMs(run.duration_ms)} · ${formatCalendarTime(run.started_at, now)}`}
        leading={<Icon as={mark.icon} className={cn("size-6", mark.className)} />}
      />
      <View className="gap-3.5">
        {run.error && (
          <Text selectable className="mx-4 overflow-hidden rounded-xl bg-card px-4 py-3 font-mono text-row text-destructive">
            {run.error}
          </Text>
        )}
        {run.started_by && <StarterCard startedBy={run.started_by} inputs={run.inputs} />}
        {steps.length > 0 && (
          <Well title="Steps" className="mx-4">
            {steps.map((step) => (
              <StepRow key={step.name} step={step} runId={run.id} />
            ))}
          </Well>
        )}
        <Well title="Logs" className="rounded-none bg-surface-2">
          <Text selectable className={cn("px-4 pb-3 pt-1", run.logs === "" ? "text-label text-muted-foreground" : "font-mono text-row")}>
            {run.logs === "" ? "It logged nothing." : run.logs}
          </Text>
        </Well>
      </View>
    </ScreenScroll>
  );
};

// A run as the web's run dialog shows it: its outcome, its error, its event's durable steps, then its logs.
export const AutomationRunScreen = () => {
  const { id = "", runId = "" } = useLocalSearchParams<{ id: string; runId: string }>();
  const { data: run, error, isPending, isRefetching, refetch } = useFetchAutomationRun(id, runId);
  return (
    <Screen title="Run">
      {!run && (
        <ScreenFill>
          {isPending && <RecordSkeleton message="Loading the run" />}
          {error && <ErrorDisplay error={error} notFound="This run is gone, or you can't see it." />}
        </ScreenFill>
      )}
      {run && <RunBody run={run} refreshing={isRefetching} onRefresh={() => void refetch()} />}
    </Screen>
  );
};
