import { isTraceName } from "@nexul/client-core/attachmentTrace";
import { splitMessageBody, type MessageBodySegment } from "@nexul/client-core/chat";

import { ChatHtmlPage } from "@/components/chat/ChatHtmlPage";
import { MessageCode } from "@/components/chat/MessageCode";
import { MessageFile } from "@/components/chat/MessageFile";
import { MessageImage } from "@/components/chat/MessageImage";
import { MessageProse, PlainMessage } from "@/components/chat/MessageProse";
import { MessageTrace } from "@/components/chat/MessageTrace";

interface MessageBodyProps {
  body: string;
  mentionHandles: string[];
  // pageAuthor, the poster's name, offers html-page fences as runnable pages; left out where mayOfferPages says no.
  pageAuthor?: string | undefined;
  // plain shows the words as typed: mail, whose links must not hide where they lead, and the server's own notices.
  plain?: boolean;
}

interface MessageSegmentProps extends Omit<MessageBodyProps, "body"> {
  segment: MessageBodySegment;
}

const MessageSegment = ({ segment, mentionHandles, pageAuthor, plain }: MessageSegmentProps) => (
  <>
    {segment.kind === "image" && <MessageImage src={segment.src} alt={segment.alt} />}
    {segment.kind === "file" && !isTraceName(segment.name) && <MessageFile src={segment.src} name={segment.name} />}
    {segment.kind === "file" && isTraceName(segment.name) && (
      <MessageTrace src={segment.src}>
        <MessageFile src={segment.src} name={segment.name} />
      </MessageTrace>
    )}
    {segment.kind === "code" && pageAuthor !== undefined && segment.page && <ChatHtmlPage code={segment.code} author={pageAuthor} />}
    {segment.kind === "code" && !(pageAuthor !== undefined && segment.page) && <MessageCode code={segment.code} />}
    {segment.kind === "text" && plain && <PlainMessage text={segment.text} mentionHandles={mentionHandles} />}
    {segment.kind === "text" && !plain && <MessageProse text={segment.text} mentionHandles={mentionHandles} />}
  </>
);

export const MessageBody = ({ body, ...rest }: MessageBodyProps) =>
  splitMessageBody(body).map((segment, i) => <MessageSegment key={i} segment={segment} {...rest} />);
