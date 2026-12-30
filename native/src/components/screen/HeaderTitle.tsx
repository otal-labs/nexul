import type { ReactNode } from "react";
import { Pressable, View } from "react-native";

import { Text } from "@/components/ui/text";

interface HeaderTitleProps {
  title: string;
  leading?: ReactNode;
  trailing?: ReactNode;
  onPress?: (() => void) | undefined;
  hint?: string | undefined;
}

// A tab root's name, large at the left; the whole of it is the switch where the screen has one.
export const HeaderTitle = ({ title, leading, trailing, onPress, hint }: HeaderTitleProps) => {
  const name = (
    <>
      {leading}
      <Text role="heading" numberOfLines={1} maxFontSizeMultiplier={1.3} className="shrink font-display text-screen-title tracking-[-0.6px]">
        {title}
      </Text>
      {trailing}
    </>
  );
  return (
    <View pointerEvents="box-none" className="min-w-0 flex-1 flex-row pl-1">
      {onPress && (
        <Pressable role="button" aria-label={hint} onPress={onPress} className="min-h-12 shrink flex-row items-center gap-2.5 rounded-full pr-2 active:opacity-60">
          {name}
        </Pressable>
      )}
      {!onPress && <View className="min-h-12 shrink flex-row items-center gap-2.5">{name}</View>}
    </View>
  );
};
