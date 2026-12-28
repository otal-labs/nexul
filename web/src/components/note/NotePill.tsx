import { FileText } from "lucide-react";

import { formatBytes } from "@nexul/client-core/fileSize";

import { DialogPill } from "@/components/DialogPill";
import type { Attachment } from "@/models/Attachment";

interface NotePillProps {
  file: Attachment;
  onOpen: () => void;
}

export const NotePill = ({ file, onOpen }: NotePillProps) => (
  <DialogPill
    icon={<FileText className="size-3 text-muted-foreground" aria-hidden />}
    label={file.name}
    trailing={<span className="shrink-0 font-mono text-micro text-muted-foreground tabular-nums">{formatBytes(file.size)}</span>}
    onOpen={onOpen}
  />
);
