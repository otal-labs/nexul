import { ActionButton } from "@/components/action/ActionButton";
import { Checkbox } from "@/components/ui/checkbox";
import { useReplayFailedEvent } from "@/hooks/FailedEventHooks";
import type { FailedEvent } from "@/models/FailedEvent";
import { formatRelativeTime } from "@/utils/TimeUtility";

interface FailedEventRowProps {
  event: FailedEvent;
  // Absent for a viewer who can't delete, whose rows have nothing to pick.
  onPick?: ((on: boolean) => void) | undefined;
  picked: boolean;
}

export const FailedEventRow = ({ event, onPick, picked }: FailedEventRowProps) => {
  const replay = useReplayFailedEvent();
  return (
    <li className="flex items-start gap-3 py-3">
      {onPick && <Checkbox className="mt-1" aria-label={`Pick ${event.topic}`} checked={picked} onCheckedChange={(on) => onPick(on === true)} />}
      <div className="min-w-0 flex-1">
        <p className="flex items-baseline gap-2">
          <span className="min-w-0 truncate font-mono text-xs">{event.topic}</span>
          <span className="ml-auto shrink-0 font-mono text-xs text-muted-foreground">{formatRelativeTime(event.created_at)}</span>
        </p>
        <p className="mt-1 text-xs wrap-anywhere text-muted-foreground">{event.error}</p>
      </div>
      <ActionButton permission="instance:write" verb="replay failed events" variant="outline" size="sm" loading={replay.isPending} onClick={() => replay.mutate(event.id)}>
        Replay
      </ActionButton>
    </li>
  );
};
