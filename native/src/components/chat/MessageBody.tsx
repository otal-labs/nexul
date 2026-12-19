import { ScrollView, View } from "react-native";

import { splitMessageBody, type MessageBodySegment } from "@nexul/client-core/chat";

import { MessageImage } from "@/components/chat/MessageImage";
import { MessageMarkdown, type TaskPress } from "@/components/chat/MessageMarkdown";
import { Text } from "@/components/ui/text";
import { taskStarts } from "@/models/TaskList";

// A fenced block keeps its lines as typed and scrolls sideways rather than wrapping.
const MessageCode = ({ code }: { code: string }) => (
  <View className="rounded-md border border-border bg-surface-2 px-2.5 py-1.5">
    <ScrollView horizontal showsHorizontalScrollIndicator={false}>
      <Text className="font-mono text-row leading-5">{code}</Text>
    </ScrollView>
  </View>
);

// A file's name is the sender's, so it is escaped back into the link the line was.
const markdownText = (text: string) => text.replace(/[\\`*_[\]()<>!#]/g, "\\$&");

interface MessageSegmentProps {
  segment: MessageBodySegment;
  onTaskPress?: TaskPress | undefined;
}

const MessageSegment = ({ segment, onTaskPress }: MessageSegmentProps) => (
  <>
    {segment.kind === "image" && <MessageImage src={segment.src} alt={segment.alt} />}
    {segment.kind === "code" && <MessageCode code={segment.code} />}
    {segment.kind === "text" && <MessageMarkdown markdown={segment.text} onTaskPress={onTaskPress} />}
    {segment.kind === "file" && <MessageMarkdown markdown={`[${markdownText(segment.name)}](${segment.src})`} />}
  </>
);

interface MessageBodyProps {
  body: string;
  // Gets each box's index across the whole body, counted over the text segments before its own.
  onTaskPress?: TaskPress | undefined;
}

export const MessageBody = ({ body, onTaskPress }: MessageBodyProps) => {
  const segments = splitMessageBody(body);
  const starts = taskStarts(segments.map((segment) => (segment.kind === "text" ? segment.text : "")));
  return segments.map((segment, i) => (
    <MessageSegment key={i} segment={segment} onTaskPress={onTaskPress && ((index, text) => onTaskPress((starts[i] ?? 0) + index, text))} />
  ));
};
