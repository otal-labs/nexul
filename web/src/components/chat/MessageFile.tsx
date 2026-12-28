import { PaperclipIcon } from "lucide-react";

import { downloadFile } from "@/hooks/AttachmentHooks";

interface MessageFileProps {
  src: string;
  name: string;
}

// A file a message carries, downloaded on press; its name is the sender's, so it is shown as text and saved as given.
export const MessageFile = ({ src, name }: MessageFileProps) => (
  <button
    type="button"
    onClick={() => void downloadFile(src, name)}
    className="mention-chip max-w-full"
    title={`Download ${name}`}
  >
    <PaperclipIcon className="size-[1.1em] shrink-0" aria-hidden />
    <span className="mention-chip__label truncate">{name}</span>
  </button>
);
