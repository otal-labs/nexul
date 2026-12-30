import type { ReactNode } from "react";
import { Pressable, View, type PressableProps } from "react-native";

import { ChevronRight } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { titleLines } from "@/lib/titleLines";
import { cn } from "@/lib/utils";

interface RowProps extends Omit<PressableProps, "children" | "style" | "className"> {
  title: string;
  // A second, quieter line.
  sub?: ReactNode;
  // A status glyph, a disc or an avatar; the title starts after it.
  leading?: ReactNode;
  // The right end of the second line: when it happened, or that it is off.
  end?: ReactNode;
  // A value, an avatar, a button.
  trailing?: ReactNode;
  // Says the row opens another screen where nothing else in the group does.
  chevron?: boolean;
  // Inside a Well the sides are 16, on the open screen 20.
  inset?: boolean;
  // Finished or read: it steps back.
  quiet?: boolean;
  lines?: number;
  className?: string | undefined;
}

// The one list row: a mark, a title, what matters at the right. No rule between rows; groups are told apart by space.
export const Row = ({ title, sub, leading, end, trailing, chevron = false, inset = false, quiet = false, lines = titleLines(), className, onPress, ...press }: RowProps) => {
  const frame = cn("min-h-12 flex-row items-center gap-3 py-2", !!sub && !inset && "min-h-[66px]", inset ? "px-4" : "px-5", className);
  const body = (
    <>
      {leading}
      <View className="min-w-0 flex-1 gap-0.5">
        <Text numberOfLines={lines} className={cn("text-body font-medium tracking-[-0.2px]", quiet && "text-muted-foreground")}>
          {title}
        </Text>
        {typeof sub === "string" && (
          <View className="flex-row items-center gap-3">
            <Text numberOfLines={1} className="min-w-0 flex-1 text-row text-muted-foreground">
              {sub}
            </Text>
            {typeof end === "string" && <Text className="text-row text-muted-foreground">{end}</Text>}
            {typeof end !== "string" && end}
          </View>
        )}
        {typeof sub !== "string" && sub}
      </View>
      {typeof trailing === "string" && <Text className="text-row tabular-nums text-muted-foreground">{trailing}</Text>}
      {typeof trailing !== "string" && trailing}
      {chevron && <Icon as={ChevronRight} className="size-4 text-faint" />}
    </>
  );
  const spoken = press["aria-label"];
  if (!onPress)
    return (
      <View accessible={!!spoken} aria-label={spoken} className={frame}>
        {body}
      </View>
    );
  return (
    <Pressable role="button" onPress={onPress} className={cn(frame, "active:bg-accent")} {...press}>
      {body}
    </Pressable>
  );
};
