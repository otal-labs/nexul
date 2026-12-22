import { useState } from "react";

import { waitingWhy } from "@nexul/client-core/playQueue";
import { linkedTicketKey, type LinkedTicket } from "@nexul/client-core/ticketLinks";

import { TrailDetail } from "@/components/play/TrailDetail";
import { TrailStateIcon } from "@/components/play/TrailStateIcon";
import { Button } from "@/components/ui/button";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useAgreeToPiece, useWithdrawPiece } from "@/hooks/GoalRunHooks";
import { useFetchAssignablePlays } from "@/hooks/PlayHooks";
import { usePersonNamer } from "@/hooks/usePersonNamer";
import type { GoalPiece, GoalPieceState, GoalRuns } from "@/models/GoalRuns";
import { useWorkspaceStore } from "@/stores/workspaceStore";

interface GoalPieceRunProps {
  goalId: string;
  projectId: string;
  goal: GoalRuns;
  piece: GoalPiece | undefined;
  siblings: LinkedTicket[];
}

const RUN_LABEL: Record<Exclude<GoalPieceState, "" | "queued">, string> = {
  running: "Running",
  waiting: "Waiting on an answer",
  failed: "Failed",
  done: "Run finished",
};

const waitingLine = (piece: GoalPiece, paused: string, agreed: string): string => {
  if (piece.state === "queued") return `Queued for ${agreed} · ${waitingWhy({ status: "queued", reason: piece.reason ?? "", target_type: "ticket" })}`;
  if (paused) return `Paused by ${paused}`;
  if (!agreed) return "";
  return piece.blocked ? `${agreed} runs it once unblocked` : `${agreed} runs it next`;
};

// One piece's run under its row: its state, who runs it next, and the viewer's own yes or no to running it.
export const GoalPieceRun = ({ goalId, projectId, goal, piece, siblings }: GoalPieceRunProps) => {
  const { data: me } = useFetchMe();
  const nameOf = usePersonNamer();
  const agree = useAgreeToPiece(goalId);
  const withdraw = useWithdrawPiece(goalId);
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data: plays } = useFetchAssignablePlays(workspaceId, projectId);
  const [open, setOpen] = useState(false);
  if (!piece || !goal.approval || piece.ticket_done) return null;

  const mine = me?.user.id;
  const going = piece.state === "running" || piece.state === "waiting";
  const paused = siblings.filter((t) => piece.paused_by?.includes(t.id)).map(linkedTicketKey).join(", ");
  const line = waitingLine(piece, paused, piece.agreed_by && nameOf(piece.agreed_by));
  // The list holds only the plays the viewer may run here.
  const mayRun = !!plays?.some((play) => play.id === goal.approval?.play_id);
  const canAgree = mayRun && !going && piece.state !== "queued" && piece.agreed_by === "" && (piece.developer === "" || piece.developer === mine);
  const canWithdraw = !going && piece.agreed_by !== "" && piece.agreed_by === mine;
  const run = piece.state !== "" && piece.state !== "queued" ? piece.state : undefined;

  return (
    <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">
      {run && (
        <button type="button" className="hit-area inline-flex items-center gap-1 underline-offset-4 hover:underline" onClick={() => setOpen(true)}>
          <TrailStateIcon state={run} />
          {RUN_LABEL[run]}
        </button>
      )}
      {line && <span>{line}</span>}
      {/* One button for the yes and for taking it back, so the keyboard stays on it as one becomes the other. */}
      {(canAgree || canWithdraw) && (
        <Button
          variant={canAgree ? "outline" : "ghost"}
          size="sm"
          className="h-7 text-xs"
          disabled={agree.isPending || withdraw.isPending}
          onClick={() => (canAgree ? agree : withdraw).mutate(piece.ticket_id)}
        >
          {canAgree && (run ? "Run again on my computer" : "Run on my computer")}
          {canWithdraw && "Don't run it"}
        </Button>
      )}
      {piece.trail_id && <TrailDetail trailId={open ? piece.trail_id : null} onClose={() => setOpen(false)} />}
    </div>
  );
};
