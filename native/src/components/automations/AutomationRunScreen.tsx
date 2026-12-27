import { KEPT_FROM_EARLIER, keptFromEarlier, runOutcomeWords, runStart, stepTiming, type AutomationRun, type AutomationRunStep } from "@nexul/client-core/automationRun";
import { formatDurationMs } from "@nexul/client-core/duration";
import { Stack, useLocalSearchParams } from "expo-router";
import CircleCheck from "lucide-react-native/icons/circle-check";
import CircleX from "lucide-react-native/icons/circle-x";
import { ScrollView, View } from "react-native";

import { outcomeMark } from "@/components/automations/automationMarks";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { FactRow } from "@/components/FactRow";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Microheader } from "@/components/Microheader";
import { RefreshList } from "@/components/RefreshList";
import { ScreenHeader } from "@/components/ScreenHeader";
import { SettingsCard } from "@/components/SettingsCard";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useFetchAutomationRun } from "@/hooks/AutomationHooks";
import { useMemberNamer } from "@/hooks/PeopleHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { formatCalendarTime } from "@/lib/time";
import { cn } from "@/lib/utils";
import { useClockStore } from "@/stores/clockStore";

// One durable step in the order it started, its tries and time under its name so a long name never wraps mid-word at large text.
const StepRow = ({ step, runId, first }: { step: AutomationRunStep; runId: string; first: boolean }) => {
  const done = step.status === "done";
  const kept = keptFromEarlier(step, runId);
  return (
    <View
      accessible
      aria-label={[step.name, done ? "Done" : "Failed", step.error, stepTiming(step), kept && KEPT_FROM_EARLIER].filter(Boolean).join(", ")}
      className={cn("flex-row items-start gap-3 px-4 py-3", !first && "border-t border-border")}
    >
      <Icon as={done ? CircleCheck : CircleX} className={cn("mt-0.5 size-4", done ? "text-success" : "text-destructive")} aria-hidden />
      <View className="min-w-0 flex-1 gap-0.5">
        <Text className="font-mono text-row">{step.name}</Text>
        <Text className="font-mono text-xs text-muted-foreground">{stepTiming(step)}</Text>
        {step.error && <Text className="font-mono text-xs text-destructive">{step.error}</Text>}
        {kept && <Text className="text-xs text-muted-foreground">{KEPT_FROM_EARLIER}</Text>}
      </View>
    </View>
  );
};

// Who ran it by hand, and the values they gave.
const StarterCard = ({ startedBy, inputs }: { startedBy: string; inputs: AutomationRun["inputs"] }) => {
  const nameOf = useMemberNamer(useCurrentWorkspaceId());
  return (
    <SettingsCard title="Started by hand">
      <FactRow label="By" first>
        <Text className="text-right text-row">{nameOf(startedBy)}</Text>
      </FactRow>
      {Object.entries(inputs ?? {}).map(([name, value]) => (
        <FactRow key={name} label={name}>
          <Text selectable className="shrink text-right text-row">
            {String(value)}
          </Text>
        </FactRow>
      ))}
    </SettingsCard>
  );
};

// A run as the web's run dialog shows it: its outcome, its error, its event's durable steps, then its logs.
export const AutomationRunScreen = () => {
  const { id = "", runId = "" } = useLocalSearchParams<{ id: string; runId: string }>();
  const { data: run, error, isPending, isRefetching, refetch } = useFetchAutomationRun(id, runId);
  const now = useClockStore((s) => s.now);
  const steps = run?.steps ?? [];
  return (
    <ScrollView
      className="flex-1 bg-background"
      contentContainerClassName="pb-8"
      refreshControl={<RefreshList refreshing={isRefetching} onRefresh={() => void refetch()} />}
    >
      <Stack.Screen options={{ title: "Run" }} />
      {isPending && <LoadingDisplay message="Loading the run" />}
      {error && <ErrorDisplay error={error} notFound="This run is gone, or you can't see it." />}
      {run && (
        <ScreenHeader
          eyebrow={runStart(run)}
          title={runOutcomeWords[run.outcome].word}
          meta={`${formatDurationMs(run.duration_ms)} · ${formatCalendarTime(run.started_at, now)}`}
          leading={<Icon as={outcomeMark[run.outcome].icon} className={cn("size-5", outcomeMark[run.outcome].className)} aria-hidden />}
          className="pt-2"
        />
      )}
      {run && (
        <View className="gap-6 px-4">
          {run.error && <Text selectable className="rounded-xl border border-border bg-card px-4 py-3 font-mono text-xs text-destructive">{run.error}</Text>}
          {run.started_by && <StarterCard startedBy={run.started_by} inputs={run.inputs} />}
          {steps.length > 0 && (
            <SettingsCard title="Steps">
              {steps.map((step, i) => (
                <StepRow key={step.name} step={step} runId={run.id} first={i === 0} />
              ))}
            </SettingsCard>
          )}
          <View className="gap-1.5">
            <Microheader>Logs</Microheader>
            <View className="rounded-md bg-surface-2 p-2.5">
              <Text selectable className="font-mono text-xs leading-4">
                {run.logs === "" ? "It logged nothing." : run.logs}
              </Text>
            </View>
          </View>
        </View>
      )}
    </ScrollView>
  );
};
