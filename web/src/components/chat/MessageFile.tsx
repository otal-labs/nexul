import { PaperclipIcon } from "lucide-react";
import { toast } from "sonner";

import { errorMessage } from "@/api/client";
import { downloadFile } from "@/hooks/AttachmentHooks";

interface MessageFileProps {
  src: string;
  name: string;
}

// A file a message carries, downloaded on press; its name is the sender's, so it is shown as text and saved as given.
export const MessageFile = ({ src, name }: MessageFileProps) => (
  <button
    type="button"
    onClick={() => void downloadFile(src, name).catch((error: unknown) => toast.error(errorMessage(error)))}
    className="mention-chip max-w-full"
    title={`Download ${name}`}
  >
    <PaperclipIcon className="size-[1.1em] shrink-0" aria-hidden />
    <span className="mention-chip__label truncate">{name}</span>
  </button>
);
