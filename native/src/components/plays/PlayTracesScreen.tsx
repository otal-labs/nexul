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
import { Row } from "@/components/Row";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenScroll } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { Well } from "@/components/Well";
import { Text } from "@/components/ui/text";
import { useFetchPlayTraces, useSetPlayTraces } from "@/hooks/PlayTracesHooks";

// Off until an owner turns it on, since it copies run data out of the trail; the hint says what goes and what never does.
const PlayTracesBody = ({ traces }: { traces: PlayTraces }) => {
  const set = useSetPlayTraces();
  const dropped = playTracesDropped(traces);
  return (
    <>
      <Well className="mx-4">
        <Row
          inset
          lines={2}
          title={PLAY_TRACES_SWITCH}
          trailing={
            <ActionSwitch
              permission="instance:write"
              verb="change the instance's settings"
              label={PLAY_TRACES_SWITCH}
              value={traces.enabled}
              disabled={!traces.available || set.isPending}
              onValueChange={(enabled) => set.mutate(enabled)}
            />
          }
        />
        {traces.enabled && <Row inset quiet title={PLAY_TRACES_SINCE} trailing={playTracesCounts(traces)} />}
      </Well>
      {set.error && <ErrorDisplay error={set.error} className="pt-3" />}
      {traces.enabled && dropped !== "" && <Text className="px-5 pt-3 text-row text-muted-foreground">{dropped}</Text>}
      <Text className="px-5 pt-3 text-row text-muted-foreground">{playTracesHint(traces)}</Text>
    </>
  );
};

// The instance's play traces switch, as Settings → Instance has it on the web.
export const PlayTracesScreen = () => {
  const { data, error, isPending } = useFetchPlayTraces();
  return (
    <Screen title="Play traces">
      <ScreenScroll>
        <RecordTitle eyebrow="Instance" title="Play traces" className="pb-2" />
        <Text className="px-5 pb-4 text-body text-soft-foreground">{PLAY_TRACES_LEAD}</Text>
        {isPending && <Skeleton message="Loading play traces" rows={2} />}
        {error && <ErrorDisplay error={error} notFound="You can't see this instance's settings." />}
        {data && <PlayTracesBody traces={data} />}
      </ScreenScroll>
    </Screen>
  );
};
