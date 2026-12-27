import { automationTrigger, runOutcomeWords, runStart, type AutomationRun } from "@nexul/client-core/automationRun";
import { formatDurationMs } from "@nexul/client-core/duration";
import { Stack, useLocalSearchParams, useRouter } from "expo-router";
import { Pressable, ScrollView, View } from "react-native";

import { outcomeMark } from "@/components/automations/automationMarks";
import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { RefreshList } from "@/components/RefreshList";
import { ScreenHeader } from "@/components/ScreenHeader";
import { SettingsCard } from "@/components/SettingsCard";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useFetchAutomation, useFetchAutomationRuns } from "@/hooks/AutomationHooks";
import { formatCalendarTime } from "@/lib/time";
import { cn } from "@/lib/utils";
import { useClockStore } from "@/stores/clockStore";
import { automationStateLabel } from "@/models/Automation";

const RunRow = ({ run, automationId, first }: { run: AutomationRun; automationId: string; first: boolean }) => {
  const router = useRouter();
  const now = useClockStore((s) => s.now);
  const mark = outcomeMark[run.outcome];
  const when = `${formatDurationMs(run.duration_ms)} · ${formatCalendarTime(run.started_at, now)}`;
  return (
    <Pressable
      role="button"
      aria-label={`${runStart(run)}, ${runOutcomeWords[run.outcome].word}, ${when}`}
      onPress={() => router.push(`/more/automations/${automationId}/runs/${run.id}`)}
      className={cn("min-h-[56px] flex-row items-start gap-3 px-4 py-3 active:bg-accent", !first && "border-t border-border")}
    >
      <Icon as={mark.icon} className={cn("mt-0.5 size-4", mark.className)} aria-hidden />
      <View className="min-w-0 flex-1 gap-0.5">
        <Text numberOfLines={1} className="font-mono text-row">
          {runStart(run)}
        </Text>
        <Text numberOfLines={1} className="font-mono text-xs text-muted-foreground">
          {when}
        </Text>
        {run.outcome !== "success" && (
          <Text numberOfLines={2} className="text-xs text-destructive">
            {run.error ? `${runOutcomeWords[run.outcome].word} · ${run.error}` : runOutcomeWords[run.outcome].word}
          </Text>
        )}
      </View>
    </Pressable>
  );
};

// One automation's recent runs, newest first; each opens its steps and logs.
export const AutomationScreen = () => {
  const { id = "" } = useLocalSearchParams<{ id: string }>();
  const automation = useFetchAutomation(id);
  const runs = useFetchAutomationRuns(id);
  const a = automation.data;
  return (
    <ScrollView
      className="flex-1 bg-background"
      contentContainerClassName="pb-8"
      refreshControl={<RefreshList refreshing={runs.isRefetching} onRefresh={() => void Promise.all([automation.refetch(), runs.refetch()])} />}
    >
      <Stack.Screen options={{ title: "Automation" }} />
      {automation.isPending && <LoadingDisplay message="Loading the automation" />}
      {automation.error && <ErrorDisplay error={automation.error} notFound="This automation is gone, or you can't see it." />}
      {a && (
        <ScreenHeader
          eyebrow={a.kind === "default" ? "Default automation" : "Automation"}
          title={a.name}
          meta={`${automationStateLabel(a)} · ${automationTrigger(a.subscriptions, !!a.run_inputs)}`}
          className="pt-2"
        />
      )}
      {a && (
        <View className="gap-6 px-4">
          {a.description !== "" && <Text className="px-1 text-body text-muted-foreground">{a.description}</Text>}
          {runs.isPending && <LoadingDisplay message="Loading runs" />}
          {runs.error && <ErrorDisplay error={runs.error} className="px-0" />}
          {runs.data && runs.data.length === 0 && <EmptyRow message="No runs yet. One shows here once an event it hears arrives." />}
          {runs.data && runs.data.length > 0 && (
            <SettingsCard title="Runs">
              {runs.data.map((run, i) => (
                <RunRow key={run.id} run={run} automationId={a.id} first={i === 0} />
              ))}
            </SettingsCard>
          )}
        </View>
      )}
    </ScrollView>
  );
};
