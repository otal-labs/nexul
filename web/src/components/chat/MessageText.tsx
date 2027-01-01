import { splitDiscordTimes, type TimedTextPart } from "@nexul/client-core/discordTime";
import { tokenizeMessageText, type MessageTextPart } from "@nexul/client-core/messageText";

import { DiscordTimeChip } from "@/components/chat/DiscordTimeChip";
import { MessageLink } from "@/components/chat/MessageLink";

const MessageTextPartView = ({ part }: { part: MessageTextPart }) => (
  <>
    {part.kind === "text" && part.text}
    {part.kind === "mention" && <strong className="font-semibold">{part.text}</strong>}
    {part.kind === "link" && <MessageLink url={part.url} />}
  </>
);

interface TimedTextProps {
  part: TimedTextPart;
  mentionHandles: string[];
}

const TimedText = ({ part, mentionHandles }: TimedTextProps) => (
  <>
    {part.kind === "time" && <DiscordTimeChip time={part.time} />}
    {part.kind === "text" &&
      tokenizeMessageText(part.text, mentionHandles).map((textPart, i) => <MessageTextPartView key={i} part={textPart} />)}
  </>
);

interface MessageTextProps {
  text: string;
  mentionHandles: string[];
}

// Words as typed, with @mentions bolded, http(s) URLs linked and <t:…> codes as times.
export const MessageText = ({ text, mentionHandles }: MessageTextProps) =>
  splitDiscordTimes(text).map((part, i) => <TimedText key={i} part={part} mentionHandles={mentionHandles} />);
