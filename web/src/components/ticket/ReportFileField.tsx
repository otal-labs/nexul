import { X, type LucideIcon } from "lucide-react";

import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { useUploadAttachment } from "@/hooks/AttachmentHooks";
import type { TestFailFormData } from "@/models/TicketTest";

interface ReportFileFieldProps {
  ticketId: string;
  field: "screenshots" | "traces";
  label: string;
  accept: string;
  icon: LucideIcon;
  /** Called with 1 as files start to upload and -1 once they are done, so the report can wait for them. */
  onUploads: (change: 1 | -1) => void;
}

// A report's files upload as the ticket's own attachments, so they also list under the ticket's Attachments.
export const ReportFileField = ({ ticketId, field, label, accept, icon: Icon, onUploads }: ReportFileFieldProps) => {
  const { watch, setValue, getValues } = useFormDialogContext<TestFailFormData>();
  const upload = useUploadAttachment();
  const files = watch(field);

  const add = async (files: File[]) => {
    onUploads(1);
    for (const file of files) {
      // The hook's toast says why one was refused; the ones after it still go up.
      const attachment = await upload.mutateAsync({ owner: { ticket_id: ticketId }, file }).catch(() => undefined);
      if (attachment) setValue(field, [...getValues(field), { id: attachment.id, name: attachment.name }]);
    }
    onUploads(-1);
  };

  return (
    <div className="space-y-2">
      <label className="flex h-9 w-full cursor-pointer items-center justify-center gap-2 rounded-md border border-dashed border-border text-sm text-muted-foreground transition-colors duration-150 ease-standard hover:border-ring/40 hover:text-foreground has-[:focus-visible]:ring-[3px] has-[:focus-visible]:ring-ring/30">
        <Icon className="size-4" aria-hidden />
        {upload.isPending ? "Uploading…" : label}
        <input
          type="file"
          accept={accept}
          multiple
          className="sr-only"
          disabled={upload.isPending}
          onChange={(e) => {
            const picked = Array.from(e.target.files ?? []);
            e.target.value = "";
            void add(picked);
          }}
        />
      </label>
      {files.length > 0 && (
        <ul className="divide-y divide-border rounded-md border border-border">
          {files.map((file) => (
            <li key={file.id} className="flex items-center gap-2 px-3 py-1.5 text-sm pointer-coarse:py-3">
              <span className="min-w-0 flex-1 truncate font-mono text-xs">{file.name}</span>
              <button
                type="button"
                aria-label={`Leave out ${file.name}`}
                onClick={() => setValue(field, files.filter((s) => s.id !== file.id))}
                className="hit-area flex size-7 shrink-0 items-center justify-center rounded-md text-muted-foreground transition-colors duration-150 ease-standard hover:bg-muted/50 hover:text-foreground"
              >
                <X className="size-3.5" aria-hidden />
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
};
