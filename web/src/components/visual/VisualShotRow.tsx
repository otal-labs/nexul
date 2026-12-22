import { CircleCheck, CircleDashed, CircleDot, Undo2, Upload, type LucideIcon } from "lucide-react";
import { useRef } from "react";

import { shortSha } from "@nexul/client-core/ticketEvidence";

import { ActionButton } from "@/components/action/ActionButton";
import { MessageImage } from "@/components/chat/MessageImage";
import { EvidenceRow } from "@/components/ticket/EvidenceRow";
import { BaselineSource } from "@/components/visual/BaselineSource";
import { VisualComparison } from "@/components/visual/VisualComparison";
import { useApproveVisual, useCaptureVisual, useUndoVisualBaseline } from "@/hooks/VisualCheckHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import type { Ticket } from "@/models/Ticket";
import { baselineTicket, type VisualBaseline, type VisualShot, type VisualState } from "@/models/VisualCheck";
import { formatRelativeTime } from "@/utils/TimeUtility";

interface VisualShotRowProps {
  ticket: Ticket;
  path: string;
  width: number;
  shot: VisualShot | undefined;
  baseline: VisualBaseline | undefined;
}

const looks: Record<VisualState, { icon: LucideIcon; iconClass: string }> = {
  new: { icon: CircleDot, iconClass: "text-info" },
  changed: { icon: CircleDot, iconClass: "text-warning" },
  same: { icon: CircleCheck, iconClass: "text-success" },
};

const stateText = (shot: VisualShot | undefined): string => {
  if (!shot) return "No picture yet";
  if (shot.state === "new") return "New, nothing approved yet";
  if (shot.state === "same") return "Same as approved";
  if (!shot.changed_pixels) return "Differs, and another picture was approved since";
  return `${shot.changed_pixels.toLocaleString()} ${shot.changed_pixels === 1 ? "pixel" : "pixels"} changed`;
};

export const VisualShotRow = ({ ticket, path, width, shot, baseline }: VisualShotRowProps) => {
  const capture = useCaptureVisual(ticket.id);
  const approve = useApproveVisual(ticket.id);
  const undo = useUndoVisualBaseline();
  const inputRef = useRef<HTMLInputElement>(null);
  const name = `${path} at ${width} px`;
  const { open: confirm } = useConfirmationDialog();
  const mine = baseline?.ticket_id === ticket.id;
  const undoLabel = baseline && !mine && baseline.ticket_key ? `Undo ${baseline.ticket_key}'s approval` : "Undo approval";
  const look = shot ? looks[shot.state] : { icon: CircleDashed, iconClass: "text-muted-foreground" };

  // Another open ticket's approval is still in use there, so replacing it is asked about by name.
  const approveShot = async (approved: VisualShot) => {
    const from = baseline?.ticket_id && !mine && !baseline.ticket_merged && baselineTicket(baseline);
    const message = `The approved picture came from ${from}, which hasn't merged. Approving this one replaces it for the whole project, so ${from} will show as changed.`;
    if (from && !(await confirm({ message, confirmLabel: "Approve and replace" }))) return;
    approve.mutate({ shot: approved, baseline });
  };

  return (
    <EvidenceRow {...look}>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <p className="min-w-0 flex-1 text-sm">
          <span className="font-mono tabular-nums">{width} px</span>
          <span className="text-muted-foreground tabular-nums"> · {stateText(shot)}</span>
        </p>
        {baseline && (
          <ActionButton permission="tickets:write" projectId={ticket.project_id} verb="undo approvals" icon={Undo2} variant="ghost" size="sm" aria-label={`${undoLabel} of ${name}`} loading={undo.isPending} onClick={() => undo.mutate(baseline.id)}>
            {undoLabel}
          </ActionButton>
        )}
        <ActionButton permission="tickets:write" projectId={ticket.project_id} verb="add pictures" icon={Upload} variant="ghost" size="sm" aria-label={`${shot ? "Replace" : "Add"} picture of ${name}`} loading={capture.isPending} onClick={() => inputRef.current?.click()}>
          {shot ? "Replace" : "Add picture"}
        </ActionButton>
        {shot && shot.state !== "same" && (
          <ActionButton permission="tickets:write" projectId={ticket.project_id} verb="approve pictures" size="sm" aria-label={`Approve ${name}`} loading={approve.isPending} onClick={() => void approveShot(shot)}>
            Approve
          </ActionButton>
        )}
        <input
          ref={inputRef}
          type="file"
          accept="image/png"
          hidden
          aria-label={`Picture of ${name}`}
          onChange={(e) => {
            const file = e.target.files?.[0];
            e.target.value = "";
            if (file) capture.mutate({ path, width, file });
          }}
        />
      </div>
      {shot && (
        <p className="flex flex-wrap items-center gap-x-2 gap-y-0.5 font-mono text-xs text-muted-foreground tabular-nums">
          <span>{shot.author}{shot.by_agent && " via AI"}</span>
          {shot.commit && <span>{shortSha(shot.commit)}</span>}
          <span>{formatRelativeTime(shot.created_at)}</span>
        </p>
      )}
      {shot && shot.state !== "same" && (
        <p className="text-xs text-muted-foreground">Approving counts for the whole project at once{!ticket.finished_at && ", before this ticket merges"}.</p>
      )}
      {baseline && shot?.state !== "changed" && (
        <p className="text-xs text-muted-foreground">The picture to match was <BaselineSource baseline={baseline} ticketId={ticket.id} />.</p>
      )}
      {shot && shot.state === "new" && (
        <div className="pt-2">
          <MessageImage src={shot.picture.src} alt={name} />
        </div>
      )}
      {shot && shot.state === "changed" && baseline && (
        <div className="pt-2">
          <VisualComparison key={`${shot.picture.id}/${baseline.id}`} shot={shot} baseline={baseline} ticketId={ticket.id} />
        </div>
      )}
    </EvidenceRow>
  );
};
