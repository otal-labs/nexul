import { View } from "react-native";

import { answeredWait, isTrailActive, runDoing, trailSummary } from "@nexul/client-core/trail";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { BreakerRow } from "@/components/plays/BreakerRow";
import { QueuedRunRow } from "@/components/plays/QueuedRunRow";
import { RunMark } from "@/components/plays/RunMark";
import { RelativeTime } from "@/components/RelativeTime";
import { Row } from "@/components/Row";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useMemberNamer } from "@/hooks/PeopleHooks";
import { useFetchPlayQueue } from "@/hooks/PlayQueueHooks";
import { useFetchTargetRuns } from "@/hooks/TrailHooks";
import { useOpenRun } from "@/hooks/useOpenRun";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { isQueued } from "@/models/Play";
import type { Ticket } from "@/models/Ticket";
import type { Trail } from "@/models/Trail";

// What this viewer can do in the run: answer the question put to them, steer it, or only watch.
const actOn = (run: Trail, meId: string | undefined) => {
  const mine = run.starter_id === meId;
  if (run.state === "waiting" && mine && !answeredWait(run.state, run.question)) return "Answer";
  return run.state === "running" && (mine || run.teammates_steer) ? "Steer" : "Open";
};

const ActiveRunRow = ({ run }: { run: Trail }) => {
  const openRun = useOpenRun("board");
  const { data: me } = useFetchMe(true);
  const starter = useMemberNamer(useCurrentWorkspaceId())(run.starter_id);
  const open = () => openRun(run);
  return (
    <Row
      inset
      aria-label={`${run.play_label} ${runDoing(run.state, run.question, "ticket")}. Run started by ${starter}`}
      accessibilityHint="Opens the run"
      leading={<RunMark state={run.state} question={run.question} />}
      title={run.play_label}
      sub={
        <View className="flex-row">
          <Text numberOfLines={1} className="shrink text-row text-muted-foreground">
            {trailSummary(run.state, run.last_error, run.activity.at(-1), run.question)}
          </Text>
          <Text className="text-row tabular-nums text-muted-foreground">
            {run.starter_id === me?.user.id ? " · " : ` · ${starter} · `}
            <RelativeTime iso={run.started_at} />
          </Text>
        </View>
      }
      trailing={
        <Button variant="outline" size="sm" hitSlop={4} onPress={open}>
          <Text>{actOn(run, me?.user.id)}</Text>
        </Button>
      }
      onPress={open}
    />
  );
};

// What agents are doing on the ticket now, what waits its turn, and the loops that were stopped; each stays out while it is empty.
export const TicketWorkSection = ({ ticket }: { ticket: Ticket }) => {
  const { data: runs, error } = useFetchTargetRuns("ticket", ticket.id);
  const { data: queue } = useFetchPlayQueue("ticket", ticket.id);
  const active = runs?.filter((run) => isTrailActive(run.state)) ?? [];
  const queued = queue?.items.filter(isQueued) ?? [];
  const breakers = queue?.breakers ?? [];
  return (
    <>
      {error && <ErrorDisplay error={error} className="px-1" />}
      {active.length > 0 && (
        <Well title="Working now">
          {active.map((run) => (
            <ActiveRunRow key={run.id} run={run} />
          ))}
        </Well>
      )}
      {queued.length > 0 && (
        <Well title="Queued">
          {queued.map((item) => (
            <QueuedRunRow key={item.id} item={item} title={item.play_label} />
          ))}
        </Well>
      )}
      {breakers.length > 0 && (
        <Well title="Stopped">
          {breakers.map((breaker) => (
            <BreakerRow key={breaker.id} breaker={breaker} developerId={ticket.developer_id} />
          ))}
        </Well>
      )}
    </>
  );
};
