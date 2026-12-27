import { Stack, useLocalSearchParams } from "expo-router";
import { ScrollView, View } from "react-native";

import { OWN_TOKEN_LINE, PLAY_TOOLSET_LABELS } from "@nexul/client-core/plays";
import { tokenSplit, tokenTotal } from "@nexul/client-core/tokenUsage";
import { isTrailActive, trailSummary } from "@nexul/client-core/trail";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { FactRow } from "@/components/FactRow";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { RunContinueForm } from "@/components/plays/RunContinueForm";
import { RunStateDot } from "@/components/plays/RunStateDot";
import { RunSteerForm } from "@/components/plays/RunSteerForm";
import { RunTranscript } from "@/components/plays/RunTranscript";
import { RelativeTime } from "@/components/RelativeTime";
import { ScreenHeader } from "@/components/ScreenHeader";
import { SettingsCard } from "@/components/SettingsCard";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { useCanActOnRun, useFetchTrail, useStopRun } from "@/hooks/TrailHooks";
import type { RunTab } from "@/models/Play";
import type { Trail } from "@/models/Trail";
import { useRunNoticeStore } from "@/stores/runNoticeStore";

// How the run stands, in the web's word and hue, and when it started.
const RunStatus = ({ trail }: { trail: Trail }) => (
  <View className="flex-row items-center gap-2">
    <RunStateDot state={trail.state} />
    <Text numberOfLines={1} className="shrink text-row text-muted-foreground">
      {trailSummary(trail.state, "", null, trail.question)}
    </Text>
    <Text className="font-mono text-xs text-muted-foreground">
      <RelativeTime iso={trail.started_at} />
    </Text>
  </View>
);

// The values the run was started with, by input name, as the web's trail facts list them.
const RunInputs = ({ inputs }: { inputs: Record<string, string> }) => (
  <SettingsCard title="Inputs">
    {Object.entries(inputs).map(([name, value], i) => (
      <FactRow key={name} label={name} first={i === 0}>
        <Text selectable className="shrink font-mono text-row">
          {value}
        </Text>
      </FactRow>
    ))}
  </SettingsCard>
);

// The Nexul tools the run was given, with a narrowed run's own token, the tokens it used, and how many secrets its saved steps hide.
const RunFacts = ({ trail }: { trail: Trail }) => {
  const toolset = trail.toolset ?? "full";
  const masked = trail.masked ?? 0;
  return (
    <View className="gap-2">
      <View className="overflow-hidden rounded-xl border border-border bg-card">
        <FactRow label="Nexul tools" first>
          <Text className="text-row">{PLAY_TOOLSET_LABELS[toolset]}</Text>
        </FactRow>
        {trail.usage && (
          <FactRow label="Tokens">
            <View className="min-w-0 flex-1 items-end">
              <Text className="text-right text-row">{tokenTotal(trail.usage)}</Text>
              <Text className="text-right text-micro text-muted-foreground">{tokenSplit(trail.usage)}</Text>
            </View>
          </FactRow>
        )}
        {masked > 0 && (
          <FactRow label="Masked">
            <View className="min-w-0 flex-1 items-end">
              <Text className="text-right text-row">{masked === 1 ? "1 secret" : `${masked} secrets`}</Text>
              <Text className="text-right text-micro text-muted-foreground">Hidden before the steps were saved</Text>
            </View>
          </FactRow>
        )}
      </View>
      {toolset !== "full" && <Text className="px-1 text-row text-muted-foreground">{OWN_TOKEN_LINE}</Text>}
    </View>
  );
};

// Its inputs, the run's steps and question, then a steer while it works, Stop while it works or waits, or Continue once it ended; both for its starter or a plays:write holder only.
const RunBody = ({ trail, tab }: { trail: Trail; tab: RunTab }) => {
  const canAct = useCanActOnRun(trail);
  const stop = useStopRun();
  const active = isTrailActive(trail.state);
  return (
    <View className="gap-5 px-4">
      {trail.last_error !== "" && !active && <Text className="text-row text-destructive">{trail.last_error}</Text>}
      <RunFacts trail={trail} />
      {trail.inputs && Object.keys(trail.inputs).length > 0 && <RunInputs inputs={trail.inputs} />}
      <RunTranscript trail={trail} />
      {trail.state === "running" && <RunSteerForm trail={trail} />}
      {active && canAct && (
        <Button variant="outline" size="sm" className="self-start" aria-busy={stop.isPending} onPress={() => stop.mutate(trail.id)}>
          <Text>{stop.isPending ? "Stopping…" : "Stop run"}</Text>
        </Button>
      )}
      {stop.error && <ErrorDisplay error={stop.error} className="px-0" />}
      {!active && canAct && <RunContinueForm trail={trail} tab={tab} />}
    </View>
  );
};

// One run of a play, followed live: its frames patch the cached run, so the steps, the question and the end land here.
export const RunScreen = ({ tab }: { tab: RunTab }) => {
  const { id } = useLocalSearchParams<{ id: string }>();
  const { data: trail, error, isPending } = useFetchTrail(id);
  const notice = useRunNoticeStore((s) => (id ? s.notices[id] : undefined));
  return (
    <ScrollView className="flex-1 bg-background" contentContainerClassName="pb-8" keyboardShouldPersistTaps="handled">
      <Stack.Screen options={{ title: "Run" }} />
      {isPending && <LoadingDisplay message="Loading the run" />}
      {error && <ErrorDisplay error={error} notFound="This run doesn't exist, or you can't see it." />}
      {trail && <ScreenHeader title={trail.play_label} meta={<RunStatus trail={trail} />} className="pt-2" />}
      {trail && notice && (
        <Text role="alert" className="mx-4 mb-4 rounded-xl border border-border bg-card px-4 py-3 text-row text-warning">
          {notice}
        </Text>
      )}
      {trail && <RunBody trail={trail} tab={tab} />}
    </ScrollView>
  );
};
