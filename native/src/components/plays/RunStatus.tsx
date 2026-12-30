import { formatElapsed } from "@nexul/client-core/agentSteps";
import { trailSummary } from "@nexul/client-core/trail";

import { Moved } from "@/components/Moved";
import { RunMark } from "@/components/plays/RunMark";
import { Text } from "@/components/ui/text";
import { formatRelativeTime } from "@/lib/time";
import type { Trail } from "@/models/Trail";
import { useClockStore } from "@/stores/clockStore";

// How long it has been going, or how long it took and when that was.
export const runClock = ({ started_at, ended_at }: Pick<Trail, "started_at" | "ended_at">, now: number): string => {
  const ago = (iso: string, justNow: string, words = "") => {
    const age = formatRelativeTime(iso, now);
    return age === "now" ? justNow : `${age}${words}`;
  };
  if (!ended_at) return ago(started_at, "just started");
  const seconds = Math.max(0, Math.round((Date.parse(ended_at) - Date.parse(started_at)) / 1000));
  return `took ${formatElapsed(seconds)} · ${ago(ended_at, "just now", " ago")}`;
};

// How the run stands, in the web's word, and its time.
export const RunStatus = ({ trail }: { trail: Trail }) => {
  const now = useClockStore((s) => s.now);
  return (
    <>
      <Moved on={trail.state}>
        <RunMark state={trail.state} question={trail.question} />
      </Moved>
      <Text className="shrink text-label tabular-nums text-muted-foreground">{`${trailSummary(trail.state, "", null, trail.question)} · ${runClock(trail, now)}`}</Text>
    </>
  );
};
