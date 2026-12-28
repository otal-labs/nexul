import { DownloadIcon, FileIcon, Trash2Icon } from "lucide-react";

import { formatBytes } from "@nexul/client-core/fileSize";
import type { PermissionAction } from "@nexul/client-core/permissionActions";

import { ActionButton } from "@/components/action/ActionButton";
import { AttachmentPreviewDialog } from "@/components/attachment/AttachmentPreviewDialog";
import { downloadAttachment, useAttachmentBlob, useDeleteAttachment } from "@/hooks/AttachmentHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { useNearView } from "@/hooks/useNearView";
import { attachmentPath, isInlineImage, type Attachment } from "@/models/Attachment";

interface AttachmentRowProps {
  attachment: Attachment;
  // What deleting a file takes: write on the thing it hangs off.
  permission: PermissionAction;
  projectId?: string | undefined;
}

// Hidden until the pill is hovered or focused, so a resting pill is only thumb, name, and size; the actions then fade in
// over the size, so the pill never changes width under the pointer. A touch screen has no hover: there they sit in line, spaced for a finger.
const actionsClass =
  "absolute inset-y-0 right-0 flex items-center gap-0.5 rounded-r-full bg-card pr-1 pl-1.5 opacity-0 transition-opacity duration-150 ease-standard group-hover/pill:opacity-100 group-focus-within/pill:opacity-100 pointer-coarse:static pointer-coarse:gap-8 pointer-coarse:opacity-100";
const iconButtonClass =
  "hit-area flex size-5 shrink-0 items-center justify-center rounded-full text-muted-foreground transition-colors duration-150 ease-standard hover:bg-muted/60 hover:text-foreground";

export const AttachmentRow = ({ attachment, permission, projectId }: AttachmentRowProps) => {
  const inline = isInlineImage(attachment.content_type);
  // A thumb is the whole picture, and a ticket can hold hundreds, so each waits until its row is near the screen.
  const [ref, near] = useNearView();
  const { data: thumb } = useAttachmentBlob(inline ? attachmentPath(attachment.id) : null, undefined, near);
  const deleteAttachment = useDeleteAttachment();
  const { open: confirmDelete } = useConfirmationDialog();

  const onDelete = async () => {
    const ok = await confirmDelete({ message: `Delete ${attachment.name}? Anything that shows it loses the image.`, confirmLabel: "Delete file" });
    if (ok) deleteAttachment.mutate(attachment.id);
  };

  return (
    <li ref={ref} className="group/pill relative inline-flex max-w-full items-center gap-1.5 rounded-full border border-border bg-card py-0.5 pr-1 pl-1 text-xs">
      <span className="flex size-5 shrink-0 items-center justify-center overflow-hidden rounded-full bg-muted/60">
        {thumb && <img src={thumb} alt="" className="size-full object-cover" />}
        {!thumb && <FileIcon className="size-3 text-muted-foreground" aria-hidden />}
      </span>
      <AttachmentPreviewDialog attachment={attachment}>
        <button type="button" className="truncate rounded-sm text-foreground hover:underline">
          {attachment.name}
        </button>
      </AttachmentPreviewDialog>
      <span className="shrink-0 font-mono text-xs text-muted-foreground tabular-nums">
        {formatBytes(attachment.size)}
      </span>
      <span className={actionsClass}>
        <button
          type="button"
          aria-label={`Download ${attachment.name}`}
          className={iconButtonClass}
          onClick={() => void downloadAttachment(attachment)}
        >
          <DownloadIcon className="size-3" aria-hidden />
        </button>
        <ActionButton
          permission={permission}
          projectId={projectId}
          verb="delete files"
          variant="ghost"
          size="icon"
          icon={Trash2Icon}
          aria-label={`Delete ${attachment.name}`}
          className={iconButtonClass}
          disabled={deleteAttachment.isPending}
          onClick={() => void onDelete()}
        />
      </span>
    </li>
  );
};
