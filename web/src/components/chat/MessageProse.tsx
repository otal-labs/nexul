import { useMemo } from "react";

import { MessageBlocks } from "@/components/chat/MessageBlocks";
import { MessageText } from "@/components/chat/MessageText";
import { useRichtext } from "@/hooks/useRichtext";
import { copyPillUrls } from "@/utils/copyPillUrls";

interface MessageProseProps {
  text: string;
  mentionHandles: string[];
}

export const PlainMessage = ({ text, mentionHandles }: MessageProseProps) => (
  <p dir="auto" className="whitespace-pre-wrap [unicode-bidi:plaintext]" onCopy={copyPillUrls}>
    <MessageText text={text} mentionHandles={mentionHandles} />
  </p>
);

// A message's markdown, sized for the stream. Until the parser is in, and for a text it refuses, the words show as typed.
export const MessageProse = ({ text, mentionHandles }: MessageProseProps) => {
  const richtext = useRichtext();
  const tokens = useMemo(() => richtext?.messageTokens(text), [richtext, text]);
  return (
    <>
      {!tokens && <PlainMessage text={text} mentionHandles={mentionHandles} />}
      {tokens && (
        <div className="space-y-2 whitespace-pre-wrap" onCopy={copyPillUrls}>
          <MessageBlocks tokens={tokens} mentionHandles={mentionHandles} />
        </div>
      )}
    </>
  );
};
