import { LegendList } from "@legendapp/list/react-native";
import { automationTrigger } from "@nexul/client-core/automationRun";
import { useRouter } from "expo-router";
import { memo, useCallback } from "react";

import { Dot } from "@/components/Dot";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { RefreshList } from "@/components/RefreshList";
import { Row } from "@/components/Row";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenFill, useScreenList } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { Workflow } from "@/components/ui/glyphs";
import { Text } from "@/components/ui/text";
import { automationQuery, useFetchAutomations } from "@/hooks/AutomationHooks";
import { useReadAhead } from "@/lib/readAhead";
import { automationStateLabel, type Automation } from "@/models/Automation";

const lastRunFailed = (a: Automation) => a.enabled && !a.creator_inactive && !!a.last_run && a.last_run.outcome !== "success";

// Stopped with its creator's account reads amber, on with a last run that failed red, on otherwise green, off grey.
const stateDot = (a: Automation) => {
  if (!a.enabled) return "bg-faint";
  if (a.creator_inactive) return "bg-warning-mark";
  return lastRunFailed(a) ? "bg-destructive" : "bg-success";
};

const AutomationRowView = ({ automation: a, onOpen }: { automation: Automation; onOpen: (id: string) => void }) => {
  const trigger = automationTrigger(a.subscriptions, !!a.run_inputs);
  const state = automationStateLabel(a);
  // On is what the green dot says; anything else is worth its words.
  const why = (lastRunFailed(a) && "Last run failed") || (state !== "On" && state);
  return (
    <Row
      aria-label={[a.name, state, lastRunFailed(a) && "last run failed", trigger].filter(Boolean).join(", ")}
      quiet={!a.enabled}
      leading={<Dot className={stateDot(a)} />}
      title={a.name}
      sub={[why, trigger].filter(Boolean).join(" · ")}
      onPress={() => onOpen(a.id)}
    />
  );
};

const AutomationRow = memo(AutomationRowView);

const AutomationFeed = ({ automations, refreshing, onRefresh }: { automations: Automation[]; refreshing: boolean; onRefresh: () => void }) => {
  const router = useRouter();
  const readAhead = useReadAhead();
  const { progressViewOffset, ...list } = useScreenList();
  const open = useCallback(
    (id: string) => {
      readAhead(automationQuery.options(id));
      router.push(`/more/automations/${id}`);
    },
    [readAhead, router],
  );
  const renderItem = useCallback(({ item }: { item: Automation }) => <AutomationRow automation={item} onOpen={open} />, [open]);
  return (
    <LegendList
      {...list}
      className="flex-1"
      data={automations}
      keyExtractor={(a) => a.id}
      estimatedItemSize={56}
      ListHeaderComponent={<RecordTitle title="Automations" meta="Code that runs on the workspace's events" />}
      ListFooterComponent={<Text className="px-5 py-3 text-row text-muted-foreground">Creating, editing and switching automations on or off stay on the web.</Text>}
      renderItem={renderItem}
      refreshControl={<RefreshList refreshing={refreshing} onRefresh={onRefresh} progressViewOffset={progressViewOffset} />}
    />
  );
};

// The workspace's automations, read-only: what each hears and whether it's on; creating, editing and switching stay on the web.
export const AutomationsScreen = () => {
  const { data, error, isPending, isRefetching, refetch } = useFetchAutomations();
  const listed = !!data && data.length > 0;
  return (
    <Screen title="Automations">
      {!listed && (
        <ScreenFill>
          <RecordTitle title="Automations" meta="Code that runs on the workspace's events" />
          {isPending && <Skeleton message="Loading automations" mark={9} sub />}
          {error && <ErrorDisplay error={error} notFound="You can't see this workspace's automations." />}
          {data && !error && <EmptyState icon={Workflow} title="No automations yet" message="Add one on the web, under Automations." />}
        </ScreenFill>
      )}
      {listed && <AutomationFeed automations={data} refreshing={isRefetching} onRefresh={() => void refetch()} />}
    </Screen>
  );
};
