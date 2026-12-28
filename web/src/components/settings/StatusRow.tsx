import { useSortable } from "@dnd-kit/sortable";
import { useState, type FocusEvent, type KeyboardEvent } from "react";

import { StatusKind } from "@nexul/client-core/boardStage";
import { nameMax } from "@nexul/client-core/textLimits";

import { isStatusIconName, StatusIcon } from "@/components/board/StatusIcon";
import { RowActionsMenu } from "@/components/settings/RowActionsMenu";
import { SettingsListRow } from "@/components/settings/SettingsListRow";
import { StatusIconPicker } from "@/components/settings/StatusIconPicker";
import { useFetchProjectTicketCounts } from "@/hooks/ProjectHooks";
import { useActionState } from "@/hooks/useActionState";
import { useDeleteStatus, useRenameStatus } from "@/hooks/StatusHooks";
import { useDraftText } from "@/hooks/useDraftText";
import { isComposing } from "@/lib/composing";
import { EASE_OUT } from "@/lib/motion";
import { cn } from "@/lib/utils";
import { statusStage, type BoardStatus } from "@/models/Status";
import { countLabel } from "@/utils/CountUtility";

interface StatusRowProps {
  projectId: string;
  status: BoardStatus;
  // First and last within its stage: a status moves only among its stage's columns.
  first: boolean;
  last: boolean;
  onMoveUp: () => void;
  onMoveDown: () => void;
}

export const StatusRow = ({ projectId, status, first, last, onMoveUp, onMoveDown }: StatusRowProps) => {
  const renameStatus = useRenameStatus();
  const deleteStatus = useDeleteStatus();
  const [editing, setEditing] = useState(false);
  const name = useDraftText(status.name);
  const icon = useDraftText(status.icon);
  const { data: counts } = useFetchProjectTicketCounts(projectId);
  const held = counts?.tickets_by_status[status.id] ?? 0;
  const draggable = useActionState({ permission: "projects:write", projectId }).state === "live";
  const { setNodeRef, setActivatorNodeRef, attributes, listeners, transform, transition, isDragging } = useSortable({
    id: status.id,
    disabled: editing || !draggable,
    transition: { duration: 200, easing: EASE_OUT },
  });

  const startEditing = () => {
    name.discard();
    icon.discard();
    setEditing(true);
  };

  // Full-replacement call so untouched fields aren't cleared; one atomic commit path.
  const commit = () => {
    const trimmed = name.text.trim();
    if (trimmed && (trimmed !== status.name || icon.dirty)) {
      void renameStatus.mutateAsync({ id: status.id, name: trimmed, kind: status.kind, icon: icon.text });
    }
    setEditing(false);
  };

  const handleGroupBlur = (event: FocusEvent<HTMLDivElement>) => {
    if (!event.currentTarget.contains(event.relatedTarget as Node | null)) commit();
  };

  const handleNameKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === "Enter" && !isComposing(event)) commit();
    if (event.key === "Escape") setEditing(false);
  };

  const stage = statusStage(status.kind);
  // The list is one stage's columns, so the first that is also the last is its only one.
  const onlyBacklog = status.kind === StatusKind.Backlog && first && last;
  const actions = (
    <RowActionsMenu
      subject={status.name}
      projectId={projectId}
      actions={[
        { label: "Rename", permission: "projects:write", verb: "rename statuses", onSelect: startEditing },
        { label: "Move up", permission: "projects:write", verb: "reorder statuses", disabled: first, onSelect: onMoveUp },
        { label: "Move down", permission: "projects:write", verb: "reorder statuses", disabled: last, onSelect: onMoveDown },
        {
          label: "Delete",
          destructive: true,
          permission: "projects:delete",
          verb: "delete statuses",
          // The server keeps a column that still holds tickets, so the menu says so instead of failing on click.
          disabled: held > 0 || onlyBacklog,
          hint: (onlyBacklog && "The only backlog column") || (held > 0 ? `Used by ${countLabel(held, "ticket")}` : undefined),
          onSelect: () => deleteStatus.mutate(status.id),
        },
      ]}
    />
  );

  return (
    <>
      {editing && (
        <li className="flex min-h-11 items-center">
          <div onBlur={handleGroupBlur} className="flex flex-1 flex-wrap items-center gap-3">
            <input
              className="min-w-0 flex-1 rounded-md border border-input px-2 py-1 text-sm"
              aria-label="Status name"
              maxLength={nameMax}
              value={name.text}
              autoFocus
              onChange={(event) => name.setText(event.target.value)}
              onKeyDown={handleNameKeyDown}
            />
            <StatusIconPicker label="Icon" value={icon.text} onChange={icon.setText} />
          </div>
        </li>
      )}
      {!editing && (
        <SettingsListRow
          ref={setNodeRef}
          style={{ transform: transform ? `translate3d(0, ${Math.round(transform.y)}px, 0)` : undefined, transition }}
          className={cn("bg-card", isDragging && "z-10 rounded-md shadow-elevated")}
          handleRef={setActivatorNodeRef}
          handleProps={draggable ? { ...attributes, ...listeners, "aria-label": `Reorder ${status.name}` } : undefined}
          lead={
            <>
              {isStatusIconName(status.icon) && <StatusIcon icon={status.icon} className={cn("size-3.5", stage.text)} />}
              {!isStatusIconName(status.icon) && <span className={cn("size-2 rounded-full", stage.dot)} aria-hidden />}
            </>
          }
          name={<span className="truncate font-medium" title={status.name}>{status.name}</span>}
          count={counts && countLabel(held, "ticket")}
          actions={actions}
        />
      )}
    </>
  );
};
