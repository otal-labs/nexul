import { Clock, OctagonPause } from "lucide-react";
import { useState } from "react";

import { personLabel } from "@nexul/client-core/person";
import { waitingLines } from "@nexul/client-core/playQueue";

import { Button } from "@/components/ui/button";
import { EnterList } from "@/components/EnterList";
import { ReadinessFixLink } from "@/components/pairing/ReadinessFixLink";
import { WaitingCheckoutFix } from "@/components/play/WaitingCheckoutFix";
import { useFetchPlayQueue, useCancelQueuedRun, useResetBreaker } from "@/hooks/PlayQueueHooks";
import { useRowGlide, leavingRowClass } from "@/hooks/useRowGlide";
import { useFetchMe } from "@/hooks/AuthHooks";
import { usePerson } from "@/hooks/PeopleHooks";
import { useActionState } from "@/hooks/useActionState";
import type { PlayType } from "@/models/Play";
import { checkoutPasses } from "@/models/Pairing";
import type { PlayBreaker, PlayQueueItem } from "@/models/PlayQueue";
import { hasAutoPlaySignals, trippedBreakers, waitingRuns, waitingLink } from "@/utils/PlayQueueUtility";
import { cn } from "@/lib/utils";

// A rail signal: the status hue on the icon, plain text over a muted line, the one action trailing as a quiet ghost.
const signalRowClass = "flex items-start gap-2 rounded-md px-2 py-1.5 text-xs";
const signalActionClass = "-my-1 h-6 px-1.5 text-xs text-muted-foreground hover:text-foreground";

interface QueuedRunRowProps {
  item: PlayQueueItem;
  // Called as the row starts to leave, so the list can glide the rows under it up once it is gone.
  onLeave: () => void;
}

// Cancel is for the person the run lands on or an autoplays:write holder, as the server checks.
export const QueuedRunRow = ({ item, onLeave }: QueuedRunRowProps) => {
  const person = personLabel(usePerson(item.person_id));
  const { data: me } = useFetchMe();
  const canWrite = useActionState({ permission: "autoplays:write" }).state === "live";
  const cancel = useCancelQueuedRun();
  const [leaving, setLeaving] = useState(false);
  const mine = me?.user.id === item.person_id;
  const fixes = mine && item.status === "queued" ? checkoutPasses(item.waiting_on ?? []) : [];
  const link = fixes.length === 0 ? waitingLink(item) : undefined;
  const lines = waitingLines(item);
  const canCancel = item.status === "queued" && (mine || canWrite);

  const onCancel = () => {
    setLeaving(true);
    onLeave();
    cancel.mutate(item.id, { onError: () => setLeaving(false) });
  };

  return (
    <li data-leaving={leaving || undefined} className={cn(leavingRowClass, signalRowClass)}>
      <Clock className="mt-0.5 size-3.5 shrink-0 text-info" aria-hidden />
      <div className="min-w-0 flex-1">
        <p className="[overflow-wrap:anywhere]">{item.play_label} queued</p>
        {lines.map((line, i) => (
          <p key={i} className="text-muted-foreground [overflow-wrap:anywhere]">
            {i === 0 && `${person} · `}
            {line}
            {i === lines.length - 1 && mine && link && (
              <>
                {" · "}
                <ReadinessFixLink {...link} />
              </>
            )}
          </p>
        ))}
        {fixes.map((pass) => (
          <WaitingCheckoutFix key={pass.computer_id} projectId={item.project_id} pass={pass} />
        ))}
      </div>
      {canCancel && (
        <Button variant="ghost" size="sm" className={signalActionClass} aria-label={`Cancel ${item.play_label}`} disabled={leaving} onClick={onCancel}>
          Cancel
        </Button>
      )}
    </li>
  );
};

interface BreakerRowProps {
  breaker: PlayBreaker;
  // The ticket's developer, who may reset as an autoplays:write holder may.
  developerId: string | undefined;
}

// A tripped loop breaker: the play's automatic runs here wait for a person, who resets it.
const BreakerRow = ({ breaker, developerId }: BreakerRowProps) => {
  const { data: me } = useFetchMe();
  const canWrite = useActionState({ permission: "autoplays:write" }).state === "live";
  const reset = useResetBreaker();
  const canReset = canWrite || (!!developerId && me?.user.id === developerId);

  return (
    <li className={signalRowClass}>
      <OctagonPause className="mt-0.5 size-3.5 shrink-0 text-warning" aria-hidden />
      <div className="min-w-0 flex-1">
        <p className="[overflow-wrap:anywhere]">{breaker.play_label} stopped by its loop breaker</p>
        <p className="text-muted-foreground [overflow-wrap:anywhere]">{breaker.reason} · runs you start still go</p>
      </div>
      {canReset && (
        <Button
          variant="ghost"
          size="sm"
          className={signalActionClass}
          aria-label={`Reset ${breaker.play_label}'s loop breaker`}
          disabled={reset.isPending}
          onClick={() => reset.mutate(breaker.id)}
        >
          Reset
        </Button>
      )}
    </li>
  );
};

interface AutoPlaySignalsProps {
  targetType: PlayType;
  targetId: string;
  developerId?: string;
}

// What auto plays have waiting here now; what already happened is in the thread.
export const AutoPlaySignals = ({ targetType, targetId, developerId }: AutoPlaySignalsProps) => {
  const { data: queue } = useFetchPlayQueue(targetType, targetId);
  const { ref: glideRef, prepare } = useRowGlide();

  return (
    queue &&
    hasAutoPlaySignals(queue) && (
      <div ref={glideRef}>
        <EnterList className="flex flex-col">
          {trippedBreakers(queue).map((b) => (
            <BreakerRow key={b.id} breaker={b} developerId={developerId} />
          ))}
          {waitingRuns(queue).map((item) => (
            <QueuedRunRow key={item.id} item={item} onLeave={prepare} />
          ))}
        </EnterList>
      </div>
    )
  );
};
