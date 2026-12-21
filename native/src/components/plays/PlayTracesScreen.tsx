import { Stack } from "expo-router";
import { ScrollView, View } from "react-native";

import {
  PLAY_TRACES_LEAD,
  PLAY_TRACES_SINCE,
  PLAY_TRACES_SWITCH,
  playTracesCounts,
  playTracesDropped,
  playTracesHint,
  type PlayTraces,
} from "@nexul/client-core/playTraces";

import { ActionSwitch } from "@/components/action/ActionSwitch";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { FactRow } from "@/components/FactRow";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ScreenHeader } from "@/components/ScreenHeader";
import { SettingsCard } from "@/components/SettingsCard";
import { Text } from "@/components/ui/text";
import { useFetchPlayTraces, useSetPlayTraces } from "@/hooks/PlayTracesHooks";

// Off until an owner turns it on, since it copies run data out of the trail; the hint says what goes and what never does.
const PlayTracesBody = ({ traces }: { traces: PlayTraces }) => {
  const set = useSetPlayTraces();
  const dropped = playTracesDropped(traces);
  return (
    <View className="gap-6">
      <View className="gap-2">
        <SettingsCard>
          <View className="min-h-12 flex-row items-center gap-3 px-4 py-2.5">
            <Text className="min-w-0 flex-1 text-body">{PLAY_TRACES_SWITCH}</Text>
            <ActionSwitch
              permission="instance:write"
              verb="change the instance's settings"
              label={PLAY_TRACES_SWITCH}
              value={traces.enabled}
              disabled={!traces.available || set.isPending}
              onValueChange={(enabled) => set.mutate(enabled)}
            />
          </View>
        </SettingsCard>
        <Text className="px-1 text-row text-muted-foreground">{playTracesHint(traces)}</Text>
        {set.error && <ErrorDisplay error={set.error} className="px-1" />}
      </View>
      {traces.enabled && (
        <View className="gap-2">
          <SettingsCard>
            <FactRow first label={PLAY_TRACES_SINCE}>
              <Text className="text-right font-mono text-row">{playTracesCounts(traces)}</Text>
            </FactRow>
          </SettingsCard>
          {dropped !== "" && <Text className="px-1 text-row text-muted-foreground">{dropped}</Text>}
        </View>
      )}
    </View>
  );
};

// The instance's play traces switch, as Settings → Instance has it on the web.
export const PlayTracesScreen = () => {
  const { data, error, isPending } = useFetchPlayTraces();
  return (
    <ScrollView className="flex-1 bg-background" contentContainerClassName="pb-8">
      <Stack.Screen options={{ title: "Play traces" }} />
      <ScreenHeader eyebrow="Instance" title="Play traces" meta={data ? (data.enabled ? "On" : "Off") : undefined} className="pt-2" />
      <View className="gap-6 px-4">
        <Text className="px-1 text-body text-muted-foreground">{PLAY_TRACES_LEAD}</Text>
        {isPending && <LoadingDisplay message="Loading play traces" />}
        {error && <ErrorDisplay error={error} notFound="You can't see this instance's settings." className="px-0" />}
        {data && <PlayTracesBody traces={data} />}
      </View>
    </ScrollView>
  );
};
