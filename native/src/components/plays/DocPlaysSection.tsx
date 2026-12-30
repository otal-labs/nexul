import { useState } from "react";
import { View } from "react-native";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { BreakerRow } from "@/components/plays/BreakerRow";
import { PlayStartRow } from "@/components/plays/PlayStartRow";
import { QueuedRunRow } from "@/components/plays/QueuedRunRow";
import { RunRow } from "@/components/plays/RunRow";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { useFetchApplicablePlays } from "@/hooks/PlayHooks";
import { useFetchPlayQueue } from "@/hooks/PlayQueueHooks";
import { useFetchTargetRuns } from "@/hooks/TrailHooks";
import { useOpenRun } from "@/hooks/useOpenRun";
import { isQueued } from "@/models/Play";

const FIRST = 5;
const MORE = 20;

// The plays this doc offers, its tripped loop breakers, the auto runs queued on it, and its runs, newest first; empty parts stay out.
export const DocPlaysSection = ({ docId, projectId }: { docId: string; projectId: string }) => {
  const [shown, setShown] = useState(FIRST);
  const openRun = useOpenRun("more");
  const { data: plays } = useFetchApplicablePlays(projectId, "doc", undefined);
  const { data: queue } = useFetchPlayQueue("doc", docId);
  const { data: runs, error } = useFetchTargetRuns("doc", docId);
  const runnable = plays?.filter((play) => play.can_run) ?? [];
  const queued = queue?.items.filter(isQueued) ?? [];
  const breakers = queue?.breakers ?? [];
  const hidden = (runs?.length ?? 0) - shown;

  return (
    <View className="gap-3.5">
      {runnable.length > 0 && (
        <Well title="Plays">
          {runnable.map((play) => (
            <PlayStartRow key={play.id} play={play} docId={docId} projectId={projectId} />
          ))}
        </Well>
      )}
      {breakers.length > 0 && (
        <Well title="Stopped">
          {breakers.map((breaker) => (
            <BreakerRow key={breaker.id} breaker={breaker} />
          ))}
        </Well>
      )}
      {queued.length > 0 && (
        <Well title="Queued" trailing={String(queued.length)}>
          {queued.map((item) => (
            <QueuedRunRow key={item.id} item={item} title={item.play_label} />
          ))}
        </Well>
      )}
      {error && <ErrorDisplay error={error} className="px-1" />}
      {runs && runs.length > 0 && (
        <Well title="Runs" trailing={String(runs.length)}>
          {runs.slice(0, shown).map((run) => (
            <RunRow key={run.id} run={run} title={run.play_label} onOpen={openRun} />
          ))}
          {hidden > 0 && (
            <Button variant="ghost" size="sm" className="ml-9 self-start" onPress={() => setShown((n) => n + MORE)}>
              <Text className="text-muted-foreground">{`${hidden} more`}</Text>
            </Button>
          )}
        </Well>
      )}
    </View>
  );
};
