import { LegendList } from "@legendapp/list/react-native";
import { automationTrigger, runOutcomeWords, runStart, type AutomationRun } from "@nexul/client-core/automationRun";
import { formatDurationMs } from "@nexul/client-core/duration";
import { useLocalSearchParams, useRouter } from "expo-router";
import { memo, useCallback } from "react";
import { View } from "react-native";

import { outcomeMark } from "@/components/automations/automationMarks";
import { Chip, ChipWell } from "@/components/Chip";
import { Dot } from "@/components/Dot";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { RefreshList } from "@/components/RefreshList";
import { Row } from "@/components/Row";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenFill, useScreenList } from "@/components/screen/Screen";
import { SectionHead } from "@/components/SectionHead";
import { RecordSkeleton, Skeleton } from "@/components/Skeleton";
import { Zap } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { When } from "@/components/When";
import { useFetchAutomation, useFetchAutomationRuns } from "@/hooks/AutomationHooks";
import { formatCalendarTime } from "@/lib/time";
import { cn } from "@/lib/utils";
import { automationStateLabel, type Automation } from "@/models/Automation";

const RunRowView = ({ run, onOpen }: { run: AutomationRun; onOpen: (run: AutomationRun) => void }) => {
  const mark = outcomeMark[run.outcome];
  const { word } = runOutcomeWords[run.outcome];
  const failed = run.outcome !== "success";
  return (
    <Row
      aria-label={[runStart(run), word, run.error, formatDurationMs(run.duration_ms), formatCalendarTime(run.started_at)].filter(Boolean).join(", ")}
      leading={<Icon as={mark.icon} className={cn("size-[18px]", mark.className)} />}
      title={runStart(run)}
      sub={
        <Text numberOfLines={2} className={cn("text-row tabular-nums", failed ? "text-destructive" : "text-muted-foreground")}>
          {failed ? [word, run.error].filter(Boolean).join(" · ") : formatDurationMs(run.duration_ms)}
        </Text>
      }
      trailing={<When iso={run.started_at} />}
      onPress={() => onOpen(run)}
    />
  );
};

const RunRow = memo(RunRowView);

const AutomationHead = ({ automation: a }: { automation: Automation }) => (
  <>
    <RecordTitle eyebrow={a.kind === "default" ? "Default automation" : "Automation"} title={a.name} className="pb-3" />
    <ChipWell>
      <Chip leading={<Dot className={(!a.enabled && "bg-faint") || (a.creator_inactive && "bg-warning-mark") || "bg-success"} />} label={automationStateLabel(a)} />
      <Chip leading={<Icon as={Zap} className="size-4 text-muted-foreground" />} label={automationTrigger(a.subscriptions, !!a.run_inputs)} />
    </ChipWell>
    {a.description !== "" && <Text className="px-5 pt-3.5 text-body text-soft-foreground">{a.description}</Text>}
    <SectionHead className="mt-2">Runs</SectionHead>
  </>
);

const AutomationRuns = ({ automation, onRefresh }: { automation: Automation; onRefresh: () => void }) => {
  const router = useRouter();
  const { progressViewOffset, ...list } = useScreenList();
  const { data, error, isPending, isRefetching, refetch } = useFetchAutomationRuns(automation.id);
  const open = useCallback((run: AutomationRun) => router.push(`/more/automations/${automation.id}/runs/${run.id}`), [router, automation.id]);
  const renderItem = useCallback(({ item }: { item: AutomationRun }) => <RunRow run={item} onOpen={open} />, [open]);
  return (
    <LegendList
      {...list}
      className="flex-1"
      data={data ?? []}
      keyExtractor={(run) => run.id}
      estimatedItemSize={56}
      ListHeaderComponent={<AutomationHead automation={automation} />}
      ListEmptyComponent={
        <View>
          {isPending && <Skeleton message="Loading runs" sub />}
          {error && <ErrorDisplay error={error} />}
          {data && <Text className="px-5 py-2 text-label text-muted-foreground">No runs yet. One shows here once an event it hears arrives.</Text>}
        </View>
      }
      renderItem={renderItem}
      refreshControl={
        <RefreshList
          refreshing={isRefetching}
          onRefresh={() => {
            onRefresh();
            void refetch();
          }}
          progressViewOffset={progressViewOffset}
        />
      }
    />
  );
};

// One automation's recent runs, newest first; each opens its steps and logs.
export const AutomationScreen = () => {
  const { id = "" } = useLocalSearchParams<{ id: string }>();
  const { data, error, isPending, refetch } = useFetchAutomation(id);
  return (
    <Screen title={data?.name ?? "Automation"}>
      {!data && (
        <ScreenFill>
          {isPending && <RecordSkeleton message="Loading the automation" />}
          {error && <ErrorDisplay error={error} notFound="This automation is gone, or you can't see it." />}
        </ScreenFill>
      )}
      {data && <AutomationRuns automation={data} onRefresh={() => void refetch()} />}
    </Screen>
  );
};
