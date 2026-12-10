import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { Switch } from "@/components/ui/switch";
import { useHasInstancePermission } from "@/hooks/AccessHooks";
import { usePlayTraces, useSetPlayTraces } from "@/hooks/PlayTracesHooks";
import type { PlayTraces } from "@/models/PlayTraces";

const droppedCount = (t: PlayTraces) => t.dropped.queue_full + t.dropped.unreachable + t.dropped.switched_off;

const Counts = ({ traces }: { traces: PlayTraces }) => (
  <SettingsRow
    label="Since the server started"
    description={droppedCount(traces) > 0 && `${traces.dropped.unreachable} not taken by the log store, ${traces.dropped.queue_full} over the queue, ${traces.dropped.switched_off} waiting when turned off. A dropped run is not sent again.`}
  >
    <span className="text-sm text-muted-foreground tabular-nums">
      {traces.sent} sent · {droppedCount(traces)} dropped
    </span>
  </SettingsRow>
);

// Off until an owner turns it on, since it copies run data out of the trail; the text says what goes and what never does.
const PlayTracesBody = ({ traces }: { traces: PlayTraces }) => {
  const set = useSetPlayTraces();
  const canChange = useHasInstancePermission("instance:write");
  return (
    <SettingsRows>
      <SettingsRow
        label="Send play runs as traces"
        htmlFor="play-traces-enabled"
        description={
          traces.available
            ? "Each run that ends becomes one trace in the log store: the run, its turns and its tool calls, with times, tool names, the model and the outcome. Prompts, tool arguments and results, messages and people's names are never sent."
            : "This instance keeps no logs, so there is nowhere to send traces."
        }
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
      description="Follow where a play run spent its time in OpenObserve, next to the instance's own logs."
      aside={data && <SettingsStatus tone={data.enabled ? "success" : "muted"}>{data.enabled ? "On" : "Off"}</SettingsStatus>}
    >
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {data && <PlayTracesBody traces={data} />}
    </SettingsCard>
  );
};
