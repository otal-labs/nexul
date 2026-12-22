import { Timer, TriangleAlert } from "lucide-react";

import { trialCountdown, type DnsTrial } from "@nexul/client-core/dnsTrials";

import { ActionButton } from "@/components/action/ActionButton";
import { useHasInstancePermission } from "@/hooks/AccessHooks";
import { useConfirmTrial, useFetchTrials, useRetryTrial } from "@/hooks/DnsHooks";
import { useNow } from "@/hooks/useNow";

// App-wide, so a person sees an agent's change on trial wherever they are; the server reverts it, not this page.
export const DnsTrialBanner = () => {
  // Held on the account: a role of a second workspace lists it, and the server refuses it.
  const canRead = useHasInstancePermission("dns:read");
  const { data: trials } = useFetchTrials(canRead);
  const shown = trials ?? [];
  const now = useNow(shown.some((trial) => trial.state !== "failed"));

  if (shown.length === 0) return null;

  return (
    <div className="animate-in fade-in-0 slide-in-from-top-1 border-b border-border bg-card duration-200 ease-out">
      {shown.map((trial) => (
        <TrialRow key={trial.id} trial={trial} left={Date.parse(trial.deadline) - now} />
      ))}
    </div>
  );
};

const TrialRow = ({ trial, left }: { trial: DnsTrial; left: number }) => {
  if (trial.state === "failed") return <FailedTrialRow trial={trial} />;
  return <OpenTrialRow trial={trial} left={left} />;
};

const OpenTrialRow = ({ trial, left }: { trial: DnsTrial; left: number }) => {
  const confirm = useConfirmTrial();
  const reverting = trial.state === "reverting" || left <= 0;
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-2 px-3 py-2.5" data-testid="dns-trial">
      <Timer className="size-4 shrink-0 text-warning" aria-hidden />
      <p className="min-w-0 flex-1 basis-40 text-sm">
        {/* Announced when a trial arrives or starts reverting; the countdown stays out of the live region. */}
        <span role="status" aria-live="polite">
          <span className="font-semibold">{trial.label}</span> is on trial.{reverting && " Reverting…"}
        </span>{" "}
        {!reverting && (
          <>
            Reverts in <span className="font-mono tabular-nums">{trialCountdown(left)}</span> unless confirmed.
          </>
        )}
      </p>
      {!reverting && (
        <ActionButton permission="dns:write" verb="keep DNS changes" size="sm" disabled={confirm.isPending} onClick={() => confirm.mutate(trial.id)}>
          Keep change
        </ActionButton>
      )}
    </div>
  );
};

// A failed revert stays until a person retries it or keeps what it left, which also opens its gateway again.
const FailedTrialRow = ({ trial }: { trial: DnsTrial }) => {
  const confirm = useConfirmTrial();
  const retry = useRetryTrial();
  const busy = confirm.isPending || retry.isPending;
  const left = trial.left ?? [];
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-2 px-3 py-2.5" data-testid="dns-trial">
      <TriangleAlert className="size-4 shrink-0 text-destructive" aria-hidden />
      <p role="status" aria-live="polite" className="min-w-0 flex-1 basis-40 text-sm">
        Reverting <span className="font-semibold">{trial.label}</span> failed.
        {left.length > 0 && ` Still in place: ${left.join(", ")}.`}
      </p>
      <ActionButton permission="dns:delete" verb="retry DNS reverts" size="sm" variant="outline" disabled={busy} onClick={() => retry.mutate(trial.id)}>
        Retry revert
      </ActionButton>
      <ActionButton permission="dns:write" verb="keep DNS changes" size="sm" disabled={busy} onClick={() => confirm.mutate(trial.id)}>
        Keep what&apos;s left
      </ActionButton>
    </div>
  );
};
