import { useState } from "react";

import { personLabel } from "@nexul/client-core/person";
import { waitingLines } from "@nexul/client-core/playQueue";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { microheaderClass } from "@/components/Microheader";
import { TrailDetail } from "@/components/play/TrailDetail";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { PRChip } from "@/components/ticket/PRChip";
import { Button } from "@/components/ui/button";
import { useFetchAttempts, useKeepAttempt, useUnkeepAttempt } from "@/hooks/AttemptHooks";
import { useFetchMe } from "@/hooks/AuthHooks";
import { usePersonLookup } from "@/hooks/PeopleHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { cn } from "@/lib/utils";
import { attemptState, canKeep, type Attempt, type Attempts } from "@/models/Attempts";

const minutes = (attempt: Attempt) => {
  if (!attempt.started_at || !attempt.ended_at) return "";
  return `${Math.max(1, Math.round((Date.parse(attempt.ended_at) - Date.parse(attempt.started_at)) / 60_000))} min`;
};

interface AttemptRowProps {
  attempt: Attempt;
  press: Attempts;
  mine: boolean;
  onOpen: (trailId: string) => void;
}

const AttemptRow = ({ attempt, press, mine, onOpen }: AttemptRowProps) => {
  const keep = useKeepAttempt(press.id);
  const { open: confirm } = useConfirmationDialog();
  const state = attemptState(attempt, press);
  const kept = press.kept_trail_id !== "" && attempt.trail_id === press.kept_trail_id;
  const pr = attempt.pull_request;
  // A queued run's reason is a code the queue words; an ended one's is a sentence already.
  const reason = attempt.state === "queued" ? waitingLines({ status: "queued", reason: attempt.reason ?? "", target_type: "ticket" }).join("; ") : attempt.reason;

  const onKeep = async () => {
    const ok = await confirm({
      title: `Keep attempt ${attempt.number}?`,
      message: "The others stop, their runs are archived, and the open pull requests from their branches are closed, including any a person opened or pushed commits to. Nothing is merged, no branch is deleted, and you can take it back.",
      confirmLabel: "Keep",
    });
    if (ok) keep.mutate(attempt.trail_id ?? "");
  };

  return (
    <li className="flex min-w-0 items-center gap-2 px-2 py-2 text-xs">
      <div className="min-w-0 flex-1 space-y-0.5">
        <p className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
          <span className={cn("font-medium", attempt.archived ? "text-muted-foreground" : "text-foreground")}>Attempt {attempt.number}</span>
          <SettingsStatus tone={state.tone} detail={[minutes(attempt), attempt.archived && "archived"].filter(Boolean).join(" · ")}>
            {kept ? "Kept" : state.text}
          </SettingsStatus>
        </p>
        {reason && <p className="break-words text-muted-foreground">{reason}</p>}
        {(pr || attempt.trail_id) && (
          <p className="flex min-w-0 flex-wrap items-center gap-x-3">
            {attempt.trail_id && (
              <button type="button" onClick={() => onOpen(attempt.trail_id ?? "")} className="cursor-pointer rounded-sm text-muted-foreground underline-offset-2 hover:text-foreground hover:underline">
                Open run
              </button>
            )}
            {pr && (
              <PRChip pr={{ ...pr, title: attempt.branch, sha: "", state: "open" }} />
            )}
          </p>
        )}
      </div>
      {mine && press.kept_trail_id === "" && canKeep(attempt) && (
        <Button type="button" variant="outline" size="sm" className="h-7 shrink-0 px-2 text-xs" loading={keep.isPending} onClick={() => void onKeep()}>
          Keep
        </Button>
      )}
    </li>
  );
};

interface AttemptsPressProps {
  press: Attempts;
  workspaceId: string;
  onOpen: (trailId: string) => void;
}

const AttemptsPress = ({ press, workspaceId, onOpen }: AttemptsPressProps) => {
  const { data: me } = useFetchMe();
  const lookup = usePersonLookup(workspaceId);
  const undo = useUnkeepAttempt(press.id);
  const mine = me?.user.id === press.person_id;

  return (
    <div className="rounded-lg border border-border">
      <div className="flex items-center justify-between gap-2 border-b border-border px-2 py-1.5 text-xs">
        <p className="min-w-0 truncate text-muted-foreground">
          <span className="font-medium text-foreground">{press.play_label}</span> · {personLabel(lookup(press.person_id))}
        </p>
        {mine && press.kept_trail_id !== "" && (
          <Button type="button" variant="ghost" size="sm" className="h-7 shrink-0 px-2 text-xs" loading={undo.isPending} onClick={() => undo.mutate(undefined)}>
            Take back
          </Button>
        )}
      </div>
      <ul className="divide-y divide-border">
        {press.attempts.map((attempt) => (
          <AttemptRow key={attempt.number} attempt={attempt} press={press} mine={mine} onOpen={onOpen} />
        ))}
      </ul>
    </div>
  );
};

interface AttemptsSectionProps {
  ticketId: string;
  workspaceId: string;
}

// The attempts someone asked for at this ticket, side by side to compare, one of which that person keeps; nothing until there are any.
export const AttemptsSection = ({ ticketId, workspaceId }: AttemptsSectionProps) => {
  const { data: presses, error } = useFetchAttempts(ticketId);
  const [openTrailId, setOpenTrailId] = useState<string | null>(null);
  if (!error && (!presses || presses.length === 0)) return null;

  return (
    <section className="space-y-2">
      <div className="flex h-5 items-center px-2">
        <h2 className={microheaderClass}>Attempts</h2>
      </div>
      {error && <ErrorDisplay error={error} title="Couldn't load the attempts." />}
      {presses?.map((press) => <AttemptsPress key={press.id} press={press} workspaceId={workspaceId} onOpen={setOpenTrailId} />)}
      <TrailDetail trailId={openTrailId} onClose={() => setOpenTrailId(null)} />
    </section>
  );
};
