import { ScrollView, View } from "react-native";

import { isTraceName } from "@nexul/client-core/attachmentTrace";
import { splitMessageBody, type MessageBodySegment } from "@nexul/client-core/chat";
import { holdOutsideImages } from "@nexul/client-core/ticketText";

import { MessageImage } from "@/components/chat/MessageImage";
import { MessageMarkdown, type Prose, type TaskPress } from "@/components/chat/MessageMarkdown";
import { MessageTrace } from "@/components/chat/MessageTrace";
import { HeldHtmlPage } from "@/components/docs/HeldHtmlPage";
import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";
import { taskStarts } from "@/models/TaskList";

// A fenced block keeps its lines as typed and scrolls sideways rather than wrapping.
const MessageCode = ({ code, prose }: { code: string; prose: Prose }) => (
  <View className={cn("rounded-lg bg-card px-3.5 py-2.5", prose === "reader" ? "mb-5 mt-4" : "my-1.5")}>
    <ScrollView horizontal showsHorizontalScrollIndicator={false} fadingEdgeLength={{ start: 0, end: 28 }} contentContainerClassName="pr-7">
      <Text className="font-mono text-row leading-5">{code}</Text>
    </ScrollView>
  </View>
);

// A file's name is the sender's, so it is escaped back into the link the line was.
const markdownText = (text: string) => text.replace(/[\\`*_[\]()<>!#]/g, "\\$&");

// Past this a page scrolls inside its frame, the web's cap in the stream.
const STREAM_MAX_HEIGHT = 560;

interface MessageSegmentProps {
  segment: MessageBodySegment;
  pageAuthor: string | undefined;
  onTaskPress?: TaskPress | undefined;
  prose: Prose;
  mentions: string[] | undefined;
}

const MessageSegment = ({ segment, pageAuthor, onTaskPress, prose, mentions }: MessageSegmentProps) => (
  <>
    {segment.kind === "image" && <MessageImage src={segment.src} alt={segment.alt} />}
    {segment.kind === "code" && pageAuthor !== undefined && segment.page && <HeldHtmlPage code={segment.code} author={pageAuthor} maxHeight={STREAM_MAX_HEIGHT} />}
    {segment.kind === "code" && !(pageAuthor !== undefined && segment.page) && <MessageCode code={segment.code} prose={prose} />}
    {segment.kind === "text" && <MessageMarkdown markdown={segment.text} onTaskPress={onTaskPress} prose={prose} mentions={mentions} />}
    {segment.kind === "file" && !isTraceName(segment.name) && <MessageMarkdown markdown={`[${markdownText(segment.name)}](${segment.src})`} prose={prose} />}
    {segment.kind === "file" && isTraceName(segment.name) && (
      <MessageTrace src={segment.src} name={segment.name}>
        <MessageMarkdown markdown={`[${markdownText(segment.name)}](${segment.src})`} prose={prose} />
      </MessageTrace>
    )}
  </>
);

interface MessageBodyProps {
  body: string;
  // pageAuthor, who posted it, offers html-page fences as pages run on a tap; left out where mayOfferPages says no.
  pageAuthor?: string | undefined;
  // Set by a doc or ticket reader, which decides for itself; anywhere else an image on another site waits for a tap,
  // since loading it tells that site who read the message and when.
  loadOutsideImages?: boolean | undefined;
  // Gets each box's index across the whole body, counted over the text segments before its own.
  onTaskPress?: TaskPress | undefined;
  prose?: Prose;
  mentions?: string[] | undefined;
}

export const MessageBody = ({ body, pageAuthor, loadOutsideImages = false, onTaskPress, prose = "message", mentions }: MessageBodyProps) => {
  const segments = splitMessageBody(loadOutsideImages ? body : holdOutsideImages(body));
  const starts = taskStarts(segments.map((segment) => (segment.kind === "text" ? segment.text : "")));
  return segments.map((segment, i) => (
    <MessageSegment
      key={i}
      segment={segment}
      pageAuthor={pageAuthor}
      prose={prose}
      mentions={mentions}
      onTaskPress={onTaskPress && ((index, text) => onTaskPress((starts[i] ?? 0) + index, text))}
    />
  ));
};
