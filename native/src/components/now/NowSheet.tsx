import { useRouter } from "expo-router";
import { ScrollView, useWindowDimensions, View } from "react-native";

import { trailSummary } from "@nexul/client-core/trail";
import { waitingLines } from "@nexul/client-core/playQueue";

import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Orbit } from "@/components/Orbit";
import { RunQuestionCard } from "@/components/plays/RunQuestionCard";
import { RelativeTime } from "@/components/RelativeTime";
import { Row } from "@/components/Row";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Clock, Zap } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useFetchWorkspacePlays } from "@/hooks/PlayHooks";
import { useFetchWorkspaceQueued } from "@/hooks/PlayQueueHooks";
import { useNowRuns } from "@/hooks/TrailHooks";
import { runRoute } from "@/models/Play";
import type { PlayRun } from "@/models/Trail";

const runName = (run: PlayRun) => run.target_title || run.target_key || run.play_label;

// What the viewer's agents are doing across the workspace: the questions only they can answer, then what runs, then what waits its turn.
export const NowSheet = () => {
  const router = useRouter();
  const { height } = useWindowDimensions();
  const { data: plays, error, isPending } = useFetchWorkspacePlays();
  const { runs } = useNowRuns(plays ?? []);
  const queued = useFetchWorkspaceQueued(plays ?? []);
  const { data: me } = useFetchMe(true);
  const mine = runs.filter((run) => run.state === "waiting" && run.starter_id === me?.user.id && run.question);
  const others = runs.filter((run) => !mine.includes(run));
  const open = (run: PlayRun) => {
    router.back();
    router.push(runRoute("more", run.id), { withAnchor: true });
  };
  const nothing = !!plays && runs.length === 0 && queued.length === 0;
  return (
    <SheetBody>
      <SheetTitle title="Now" />
      <ScrollView style={{ maxHeight: height * 0.66 }} contentContainerClassName="gap-3 px-3 pb-1">
        {isPending && <LoadingDisplay message="Loading what runs now" />}
        {error && <ErrorDisplay error={error} />}
        {nothing && (
          <EmptyState
            size="compact"
            icon={Zap}
            title="Nothing running"
            message="A play you start shows here until it is done."
            action={
              <Button
                variant="outline"
                size="sm"
                onPress={() => {
                  router.back();
                  router.navigate("/more/plays");
                }}
              >
                <Text>Open plays</Text>
              </Button>
            }
          />
        )}
        {mine.map((run) => (
          <View key={run.id} className="gap-3 rounded-xl bg-brand-tint p-4">
            <View className="flex-row items-center gap-2">
              <Orbit size={20} live />
              <Text numberOfLines={1} className="min-w-0 shrink text-label font-semibold">
                {run.play_label}
              </Text>
              <Text numberOfLines={1} className="shrink text-row text-muted-foreground">
                {run.target_key || run.target_title}
              </Text>
            </View>
            <RunQuestionCard trail={run} bare />
          </View>
        ))}
        {others.length > 0 && (
          <Well title="Running" trailing={String(others.length)} className="bg-popover-card">
            {others.map((run) => (
              <Row
                key={run.id}
                inset
                chevron
                leading={<Orbit size={20} live={run.state !== "waiting"} />}
                title={runName(run)}
                sub={
                  <Text numberOfLines={1} className="text-row text-muted-foreground">
                    {trailSummary(run.state, run.last_error, run.activity.at(-1), run.question)} · <RelativeTime iso={run.started_at} />
                  </Text>
                }
                onPress={() => open(run)}
              />
            ))}
          </Well>
        )}
        {queued.length > 0 && (
          <Well title="Queued" trailing={String(queued.length)} className="bg-popover-card">
            {queued.map((item) => (
              <Row key={item.id} inset leading={<Icon as={Clock} className="size-5 text-muted-foreground" />} title={item.play_label} sub={waitingLines(item).join(", ")} />
            ))}
          </Well>
        )}
      </ScrollView>
    </SheetBody>
  );
};
