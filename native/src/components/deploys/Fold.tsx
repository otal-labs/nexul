import { useState, type ReactNode } from "react";
import { Pressable, View } from "react-native";
import Animated, { interpolate, useAnimatedStyle } from "react-native-reanimated";

import { ChevronDown, ChevronUp } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useEntrance, useReducedMotion } from "@/lib/motion";

const Unfolded = ({ children }: { children: ReactNode }) => {
  const reduced = useReducedMotion();
  const shown = useEntrance(180);
  const style = useAnimatedStyle(() => ({ opacity: shown.get(), transform: [{ translateY: reduced ? 0 : interpolate(shown.get(), [0, 1], [-6, 0]) }] }));
  return <Animated.View style={style}>{children}</Animated.View>;
};

interface FoldProps {
  title: string;
  trailing?: string;
  children: ReactNode;
}

// A section few open: closed until asked for, and nothing in it is mounted or fetched before that.
export const Fold = ({ title, trailing, children }: FoldProps) => {
  const [open, setOpen] = useState(false);
  return (
    <View>
      <Pressable role="button" aria-label={title} aria-expanded={open} onPress={() => setOpen((v) => !v)} className="min-h-12 flex-row items-center gap-3 px-4 active:bg-accent">
        <Text className="min-w-0 flex-1 text-body font-medium pr-0.5 tracking-[-0.2px]">{title}</Text>
        {!!trailing && <Text className="text-row tabular-nums text-muted-foreground">{trailing}</Text>}
        <Icon as={open ? ChevronUp : ChevronDown} className="size-4 text-faint" />
      </Pressable>
      {open && <Unfolded>{children}</Unfolded>}
    </View>
  );
};
