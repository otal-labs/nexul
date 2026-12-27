import { automationTrigger } from "@nexul/client-core/automationRun";
import { Stack, useRouter } from "expo-router";
import Workflow from "lucide-react-native/icons/workflow";
import { Pressable, ScrollView, View } from "react-native";

import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { RefreshList } from "@/components/RefreshList";
import { ScreenHeader } from "@/components/ScreenHeader";
import { SettingsCard } from "@/components/SettingsCard";
import { StatusTile } from "@/components/StatusTile";
import { Text } from "@/components/ui/text";
import { useFetchAutomations } from "@/hooks/AutomationHooks";
import { useSelectedWorkspace } from "@/hooks/WorkspaceHooks";
import { cn } from "@/lib/utils";
import { automationStateLabel, type Automation } from "@/models/Automation";

// Stopped with its creator's account reads amber, on with a last run that failed red, on otherwise green; an off one has no dot and a dashed tile.
const stateDot = (a: Automation) => {
  if (!a.enabled) return undefined;
  if (a.creator_inactive) return "bg-warning";
  return a.last_run && a.last_run.outcome !== "success" ? "bg-destructive" : "bg-success";
};

const AutomationRow = ({ automation: a, first }: { automation: Automation; first: boolean }) => {
  const router = useRouter();
  const trigger = automationTrigger(a.subscriptions, !!a.run_inputs);
  const state = automationStateLabel(a);
  return (
    <Pressable
      role="button"
      aria-label={`${a.name}, ${state}, ${trigger}`}
      onPress={() => router.push(`/more/automations/${a.id}`)}
      className={cn("min-h-[64px] flex-row items-center gap-3 px-4 py-3 active:bg-accent", !first && "border-t border-border")}
    >
      <StatusTile icon={Workflow} dot={stateDot(a)} dashed={!a.enabled} />
      <View className="min-w-0 flex-1 gap-0.5">
        <Text numberOfLines={1} className={cn("text-body font-medium", !a.enabled && "font-normal text-muted-foreground")}>
          {a.name}
        </Text>
        <Text numberOfLines={1} className="font-mono text-xs text-muted-foreground">
          {`${state} · ${trigger}`}
        </Text>
      </View>
    </Pressable>
  );
};

// The workspace's automations, read-only: what each hears and whether it's on; creating, editing and switching stay on the web.
export const AutomationsScreen = () => {
  const workspace = useSelectedWorkspace();
  const { data, error, isPending, isRefetching, refetch } = useFetchAutomations();
  return (
    <ScrollView
      className="flex-1 bg-background"
      contentContainerClassName="pb-8"
      refreshControl={<RefreshList refreshing={isRefetching} onRefresh={() => void refetch()} />}
    >
      <Stack.Screen options={{ title: "Automations" }} />
      <ScreenHeader eyebrow={workspace?.name} title="Automations" meta="Code that runs on the workspace's events" className="pt-2" />
      <View className="gap-6 px-4">
        {isPending && <LoadingDisplay message="Loading automations" />}
        {error && <ErrorDisplay error={error} notFound="You can't see this workspace's automations." className="px-0" />}
        {data && data.length === 0 && <EmptyRow message="No automations yet. Add one on the web, under Automations." />}
        {data && data.length > 0 && (
          <SettingsCard>
            {data.map((a, i) => (
              <AutomationRow key={a.id} automation={a} first={i === 0} />
            ))}
          </SettingsCard>
        )}
        {data && <Text className="px-1 text-row text-muted-foreground">Creating, editing and switching automations on or off stay on the web.</Text>}
      </View>
    </ScrollView>
  );
};
