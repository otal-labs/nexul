import type { ReactNode } from "react";
import { View } from "react-native";
import Animated, { interpolate, useAnimatedStyle } from "react-native-reanimated";

import { Disc } from "@/components/Disc";
import { Inbox, type Glyph } from "@/components/ui/glyphs";
import { Text } from "@/components/ui/text";
import { useEntrance, useReducedMotion } from "@/lib/motion";
import { cn } from "@/lib/utils";

interface EmptyStateProps {
  title: string;
  message?: string;
  icon?: Glyph;
  action?: ReactNode;
  // "compact" inside a section.
  size?: "default" | "compact";
}

// What would be here, in one line, and the one thing to do about it. It rises 6pt as one block, once.
export const EmptyState = ({ title, message, icon = Inbox, action, size = "default" }: EmptyStateProps) => {
  const reduced = useReducedMotion();
  const compact = size === "compact";
  const shown = useEntrance(reduced ? 150 : 220);
  const style = useAnimatedStyle(() => ({
    opacity: shown.get(),
    transform: [{ translateY: reduced ? 0 : interpolate(shown.get(), [0, 1], [6, 0]) }],
  }));
  return (
    <Animated.View accessible={!action} role="summary" style={style} className={cn("items-center px-10", compact ? "py-8" : "flex-1 justify-center pb-10")}>
      <Disc icon={icon} size={compact ? 44 : 64} />
      <Text role="heading" className={cn("text-center", compact ? "mt-3 text-body font-semibold" : "mt-5 font-display text-sheet-title tracking-[-0.3px]")}>
        {title}
      </Text>
      {message && <Text className="mt-1 max-w-72 text-center text-label text-muted-foreground">{message}</Text>}
      {action && <View className="mt-5">{action}</View>}
    </Animated.View>
  );
};
