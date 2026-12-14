import { PlusIcon } from "lucide-react";
import { useRef, type ReactNode } from "react";

import { ActionButton } from "@/components/action/ActionButton";
import { AttachmentRow } from "@/components/attachment/AttachmentRow";
import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { microheaderClass } from "@/components/Microheader";
import { useFetchAttachments, useUploadAttachment } from "@/hooks/AttachmentHooks";
import { useActionState } from "@/hooks/useActionState";
import { cn } from "@/lib/utils";
import type { AttachmentOwner } from "@/models/Attachment";

interface AttachmentsSectionProps {
  owner: SectionOwner;
  // The project the owner belongs to, when it isn't the one in view (a ticket opened from the Inbox).
  projectId?: string | undefined;
  className?: string;
  actionPlacement?: "beside-label" | "end";
  // Drawn under the files, and in place of "No files yet." when there are none.
  aside?: ReactNode;
}

// Chat attachments take only read access to the conversation, so no section shows for one.
type SectionOwner = Exclude<AttachmentOwner, { conversation_id: string }>;

const writePermission = (owner: SectionOwner): "docs:write" | "tickets:write" | "memories:write" => {
  if ("doc_id" in owner) return "docs:write";
  if ("ticket_id" in owner) return "tickets:write";
  return "memories:write";
};

// Everything pasted into the body shows up here too; files render as hover-revealing pills.
export const AttachmentsSection = ({ owner, projectId, className, actionPlacement = "beside-label", aside }: AttachmentsSectionProps) => {
  const { data, error, isPending } = useFetchAttachments(owner);
  const upload = useUploadAttachment();
  const permission = writePermission(owner);
  const canWrite = useActionState({ permission, projectId }).state === "live";
  const inputRef = useRef<HTMLInputElement | null>(null);

  return (
    <section className={cn("space-y-2", className)} aria-label="Attachments">
      <div className={cn("flex items-center gap-1.5", actionPlacement === "end" && "justify-between")}>
        <h2 className={microheaderClass}>
          Attachments
          {data && data.length > 0 && <span className="ml-1.5 tabular-nums">{data.length}</span>}
        </h2>
        <ActionButton
          permission={permission}
          projectId={projectId}
          verb="attach files"
          variant="ghost"
          size="icon"
          icon={PlusIcon}
          aria-label="Add attachment"
          className="size-5 text-muted-foreground [&_svg]:size-3.5"
          disabled={upload.isPending}
          onClick={() => inputRef.current?.click()}
        />
        {canWrite && (
          <input
            ref={inputRef}
            type="file"
            multiple
            className="sr-only"
            aria-label="Attachment file"
            onChange={(e) => {
              for (const file of Array.from(e.target.files ?? [])) upload.mutate({ owner, file });
              e.target.value = "";
            }}
          />
        )}
      </div>
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {data && data.length === 0 && !aside && <EmptyRow flush>No files yet.</EmptyRow>}
      {data && data.length > 0 && (
        <ul className="flex flex-wrap gap-1.5 pointer-coarse:gap-x-4 pointer-coarse:gap-y-7">
          {data.map((attachment) => (
            <AttachmentRow key={attachment.id} attachment={attachment} permission={permission} projectId={projectId} />
          ))}
        </ul>
      )}
      {data && aside}
    </section>
  );
};
