import { useRouter } from "expo-router";

import { formatBytes } from "@nexul/client-core/fileSize";

import { Chip } from "@/components/Chip";
import { FileText } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useFetchConversationFiles } from "@/hooks/AttachmentHooks";

interface NoteFilePillProps {
  conversationId: string;
  attachmentId: string;
}

// A note's file, found among its thread's files; it opens the read-only render, editing stays on the web.
export const NoteFilePill = ({ conversationId, attachmentId }: NoteFilePillProps) => {
  const router = useRouter();
  const { data: files } = useFetchConversationFiles(conversationId);
  const file = files?.find((f) => f.id === attachmentId);
  if (!file) return null;
  return (
    <Chip
      aria-label={`Open ${file.name}`}
      leading={<Icon as={FileText} className="size-4 text-muted-foreground" />}
      label={file.name}
      onPress={() => router.push({ pathname: "/chat/note/[id]", params: { id: file.id, name: file.name } })}
      className="my-1.5 self-start"
    >
      <Text className="text-row tabular-nums text-muted-foreground">{formatBytes(file.size)}</Text>
    </Chip>
  );
};
