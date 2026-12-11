import { Timer } from "lucide-react";

import { ActionButton } from "@/components/action/ActionButton";
import { useConfirmTrial, useFetchTrials } from "@/hooks/DnsHooks";
import { useNow } from "@/hooks/useNow";
import { useHasPermission } from "@/hooks/WorkspaceHooks";
import type { DnsTrial } from "@/models/DNS";

const countdown = (ms: number) => {
  const s = Math.max(0, Math.ceil(ms / 1000));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
};

// App-wide, so a person sees an agent's change on trial wherever they are; the server reverts it, not this page.
export const DnsTrialBanner = () => {
  const canRead = useHasPermission("dns:read");
  const { data: trials } = useFetchTrials(canRead);
  const pending = trials ?? [];
  const now = useNow(pending.length > 0);

  if (pending.length === 0) return null;

  return (
    <div role="status" aria-live="polite" className="animate-in fade-in-0 slide-in-from-top-1 border-b border-border bg-card duration-200 ease-out">
      {pending.map((trial) => (
        <TrialRow key={trial.id} trial={trial} left={Date.parse(trial.deadline) - now} />
      ))}
    </div>
  );
};

const TrialRow = ({ trial, left }: { trial: DnsTrial; left: number }) => {
  const confirm = useConfirmTrial();
  const reverting = trial.state === "reverting" || left <= 0;
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-2 px-3 py-2.5" data-testid="dns-trial">
      <Timer className="size-4 shrink-0 text-warning" aria-hidden />
      <p className="min-w-0 flex-1 basis-40 text-sm">
        <span className="font-semibold">{trial.label}</span> is on trial.{" "}
        {!reverting && (
          <>
            Reverts in <span className="font-mono tabular-nums">{countdown(left)}</span> unless confirmed.
          </>
        )}
        {reverting && "Reverting…"}
      </p>
      {!reverting && (
        <ActionButton permission="dns:write" verb="keep DNS changes" size="sm" disabled={confirm.isPending} onClick={() => confirm.mutate(trial.id)}>
          Keep change
        </ActionButton>
      )}
    </div>
  );
};
