import { createContext, useContext, useState, type ReactNode } from "react";
import { Text as Span, View } from "react-native";

import { formatDiscordTime, type DiscordTime } from "@nexul/client-core/discordTime";

import { DiscordTimePopover, type OpenTime } from "@/components/chat/DiscordTimePopover";
import { openLink } from "@/components/chat/MessageMarkdown";
import { Text } from "@/components/ui/text";
import { useAreaAccess } from "@/hooks/WorkspaceHooks";
import { useClockStore } from "@/stores/clockStore";
import { parseDiscordMarkdown, type InlinePart, type MarkdownLine } from "@nexul/client-core/discordMarkdown";
import { rtlRow, rtlText } from "@/lib/rtl";
import { textDirection, type TextDirection } from "@nexul/client-core/textDirection";
import { cn } from "@/lib/utils";

const OpenTimeContext = createContext<(open: OpenTime) => void>(() => undefined);

// A span inside the line's Text, so the popover it opens is held by the markdown's root view.
const TimeText = ({ time }: { time: DiscordTime }) => {
  const now = useClockStore((s) => (time.style === "R" ? s.now : 0));
  const openTime = useContext(OpenTimeContext);
  return (
    <Span role="button" className="underline" onPress={(e) => openTime({ time, at: { x: e.nativeEvent.pageX, y: e.nativeEvent.pageY } })}>
      {formatDiscordTime(time, now)}
    </Span>
  );
};

const LinkText = ({ url, children }: { url: string; children: ReactNode }) => {
  const canRead = useAreaAccess();
  return (
    <Span role="link" onPress={() => openLink(url, canRead)} className="underline">
      {children}
    </Span>
  );
};

const InlineParts = ({ parts }: { parts: InlinePart[] }) => parts.map((part, i) => <Inline key={i} part={part} />);

const Inline = ({ part }: { part: InlinePart }) => (
  <>
    {part.kind === "text" && part.text}
    {part.kind === "mention" && <Span className="font-medium text-brand">{part.text}</Span>}
    {part.kind === "code" && <Span className="bg-secondary font-mono">{part.text}</Span>}
    {part.kind === "bold" && (
      <Span className="font-semibold">
        <InlineParts parts={part.parts} />
      </Span>
    )}
    {part.kind === "italic" && (
      <Span className="italic">
        <InlineParts parts={part.parts} />
      </Span>
    )}
    {part.kind === "link" && (
      <LinkText url={part.url}>
        <InlineParts parts={part.parts} />
      </LinkText>
    )}
    {part.kind === "url" && <LinkText url={part.url}>{part.url}</LinkText>}
    {part.kind === "time" && <TimeText time={part.time} />}
  </>
);

const directionOf = (parts: InlinePart[]): TextDirection | undefined => {
  for (const part of parts) {
    const found = part.kind === "text" ? textDirection(part.text) : "parts" in part ? directionOf(part.parts) : undefined;
    if (found) return found;
  }
  return undefined;
};

// Set with maxLines: each line also stops after that many rendered lines, so one long line can't run the full height.
const Line = ({ line, textClassName, clamp }: { line: MarkdownLine; textClassName: string; clamp: number | undefined }) => {
  const rtl = line.kind !== "blank" && directionOf(line.parts) === "rtl";
  const text = line.kind !== "blank" && (
    <Text numberOfLines={clamp} className={cn(line.kind === "item" && "min-w-0 flex-1", textClassName)} style={rtl && rtlText}>
      <InlineParts parts={line.parts} />
    </Text>
  );
  return (
    <>
      {line.kind === "blank" && <View className="h-2" />}
      {line.kind === "text" && text}
      {line.kind === "item" && (
        <View className="flex-row gap-1.5 ps-1" style={rtl && rtlRow}>
          <Text className={textClassName}>•</Text>
          {text}
        </View>
      )}
      {line.kind === "quote" && (
        <View className="border-s-2 border-border ps-2" style={rtl && rtlRow}>
          {text}
        </View>
      )}
    </>
  );
};

interface DiscordMarkdownProps {
  text: string;
  mentionHandles?: string[];
  textClassName?: string;
  // Keeps the first source lines whole, where a clamp would cut the last one or end it in an ellipsis.
  maxLines?: number | undefined;
}

// Bot content only; nested spans are bare Text so they inherit the line's size and color.
export const DiscordMarkdown = ({ text, mentionHandles, textClassName = "text-body leading-[23px] text-soft-foreground", maxLines }: DiscordMarkdownProps) => {
  const [open, setOpen] = useState<OpenTime | null>(null);
  return (
    <OpenTimeContext value={setOpen}>
      <View className="gap-0.5">
        {parseDiscordMarkdown(text, mentionHandles).slice(0, maxLines).map((line, i) => (
          <Line key={i} line={line} textClassName={textClassName} clamp={maxLines} />
        ))}
      </View>
      <DiscordTimePopover open={open} onClose={() => setOpen(null)} />
    </OpenTimeContext>
  );
};
