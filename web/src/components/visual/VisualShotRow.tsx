import { CircleCheck, CircleDashed, CircleDot, Undo2, Upload, type LucideIcon } from "lucide-react";
import { useRef } from "react";

import { shortSha } from "@nexul/client-core/ticketEvidence";

import { ActionButton } from "@/components/action/ActionButton";
import { MessageImage } from "@/components/chat/MessageImage";
import { EvidenceRow } from "@/components/ticket/EvidenceRow";
import { VisualComparison } from "@/components/visual/VisualComparison";
import { useApproveVisual, useCaptureVisual, useUndoVisualBaseline } from "@/hooks/VisualCheckHooks";
import type { Ticket } from "@/models/Ticket";
import type { VisualShot, VisualState } from "@/models/VisualCheck";
import { formatRelativeTime } from "@/utils/TimeUtility";

interface VisualShotRowProps {
  ticket: Ticket;
  path: string;
  width: number;
  shot: VisualShot | undefined;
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
  if (!shot.changed_pixels) return "Differs from a newer approval";
  return `${shot.changed_pixels.toLocaleString()} ${shot.changed_pixels === 1 ? "pixel" : "pixels"} changed`;
};

export const VisualShotRow = ({ ticket, path, width, shot }: VisualShotRowProps) => {
  const capture = useCaptureVisual(ticket.id);
  const approve = useApproveVisual(ticket.id);
  const undo = useUndoVisualBaseline();
  const inputRef = useRef<HTMLInputElement>(null);
  const name = `${path} at ${width} px`;
  const baseline = shot?.baseline;
  const look = shot ? looks[shot.state] : { icon: CircleDashed, iconClass: "text-muted-foreground" };

  return (
    <EvidenceRow {...look}>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <p className="min-w-0 flex-1 text-sm">
          <span className="font-mono tabular-nums">{width} px</span>
          <span className="text-muted-foreground tabular-nums"> · {stateText(shot)}</span>
        </p>
        {shot && shot.state === "same" && baseline?.ticket_id === ticket.id && (
          <ActionButton permission="tickets:write" projectId={ticket.project_id} verb="undo approvals" icon={Undo2} variant="ghost" size="sm" aria-label={`Undo approval of ${name}`} loading={undo.isPending} onClick={() => undo.mutate(baseline.id)}>
            Undo approval
          </ActionButton>
        )}
        <ActionButton permission="tickets:write" projectId={ticket.project_id} verb="add pictures" icon={Upload} variant="ghost" size="sm" aria-label={`${shot ? "Replace" : "Add"} picture of ${name}`} loading={capture.isPending} onClick={() => inputRef.current?.click()}>
          {shot ? "Replace" : "Add picture"}
        </ActionButton>
        {shot && shot.state !== "same" && (
          <ActionButton permission="tickets:write" projectId={ticket.project_id} verb="approve pictures" size="sm" aria-label={`Approve ${name}`} loading={approve.isPending} onClick={() => approve.mutate(shot)}>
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
          {shot.state === "same" && baseline && <span>approved by {baseline.approved_by}</span>}
        </p>
      )}
      {shot && shot.state === "new" && (
        <div className="pt-2">
          <MessageImage src={shot.picture.src} alt={name} />
        </div>
      )}
      {shot && shot.state === "changed" && baseline && (
        <div className="pt-2">
          <VisualComparison key={`${shot.picture.id}/${baseline.id}`} shot={shot} baseline={baseline} />
        </div>
      )}
    </EvidenceRow>
  );
};
