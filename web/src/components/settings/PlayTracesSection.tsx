import {
  PLAY_TRACES_LEAD,
  PLAY_TRACES_SINCE,
  PLAY_TRACES_SWITCH,
  playTracesCounts,
  playTracesDropped,
  playTracesHint,
  type PlayTraces,
} from "@nexul/client-core/playTraces";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { Switch } from "@/components/ui/switch";
import { useHasInstancePermission } from "@/hooks/AccessHooks";
import { usePlayTraces, useSetPlayTraces } from "@/hooks/PlayTracesHooks";

const Counts = ({ traces }: { traces: PlayTraces }) => (
  <SettingsRow
    label={PLAY_TRACES_SINCE}
    description={playTracesDropped(traces)}
  >
    <span className="text-sm text-muted-foreground tabular-nums">{playTracesCounts(traces)}</span>
  </SettingsRow>
);

// Off until an owner turns it on, since it copies run data out of the trail; the text says what goes and what never does.
const PlayTracesBody = ({ traces }: { traces: PlayTraces }) => {
  const set = useSetPlayTraces();
  const canChange = useHasInstancePermission("instance:write");
  return (
    <SettingsRows>
      <SettingsRow
        label={PLAY_TRACES_SWITCH}
        htmlFor="play-traces-enabled"
        description={playTracesHint(traces)}
      >
        <Switch
          id="play-traces-enabled"
          checked={traces.enabled}
          disabled={!canChange || !traces.available || set.isPending}
          onCheckedChange={(next) => set.mutate(next)}
        />
      </SettingsRow>
      {traces.enabled && <Counts traces={traces} />}
    </SettingsRows>
  );
};

export const PlayTracesSection = () => {
  const { data, isPending, error } = usePlayTraces();
  return (
    <SettingsCard
      id="play-traces"
      title="Play traces"
      description={PLAY_TRACES_LEAD}
      aside={data && <SettingsStatus tone={data.enabled ? "success" : "muted"}>{data.enabled ? "On" : "Off"}</SettingsStatus>}
    >
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {data && <PlayTracesBody traces={data} />}
    </SettingsCard>
  );
};
