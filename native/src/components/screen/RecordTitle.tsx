import type { ReactNode } from "react";
import { View } from "react-native";

import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

interface RecordTitleProps {
  title: string;
  // One quiet line above it: a ticket's key, the project it belongs to.
  eyebrow?: string | undefined;
  // One quiet line under it: who and when, a count.
  meta?: ReactNode;
  leading?: ReactNode;
  className?: string;
}

// A title written as a whole sentence steps down, so what it is about still shows on the first screen.
const sizeFor = (length: number) => {
  if (length > 100) return "text-sheet-title tracking-[-0.1px]";
  return length > 70 ? "text-record-title-sm tracking-[-0.2px]" : "text-screen-title tracking-[-0.4px]";
};

// The top of a pushed screen's content; the header takes the title over once it scrolls away.
export const RecordTitle = ({ title, eyebrow, meta, leading, className }: RecordTitleProps) => (
  <View className={cn("gap-1 px-5 pb-4 pt-2.5", className)}>
    {!!eyebrow && (
      <Text numberOfLines={1} className="text-row font-medium text-muted-foreground">
        {eyebrow}
      </Text>
    )}
    <View className="flex-row items-center gap-3">
      {leading}
      <Text
        role="heading"
        textBreakStrategy="simple"
        numberOfLines={4}
        className={cn("shrink font-display", sizeFor(title.length))}
      >
        {title}
      </Text>
    </View>
    {typeof meta === "string" && <Text className="text-label text-muted-foreground">{meta}</Text>}
    {!!meta && typeof meta !== "string" && <View className="flex-row flex-wrap items-center gap-x-2">{meta}</View>}
  </View>
);
