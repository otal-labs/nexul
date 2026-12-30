import type { ReactNode } from "react";
import { Pressable, View } from "react-native";

import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

interface HeaderTitleProps {
  title: string;
  note?: string | undefined;
  leading?: ReactNode;
  trailing?: ReactNode;
  onPress?: (() => void) | undefined;
  hint?: string | undefined;
}

// A tab root's name, large at the left; the whole of it is the switch where the screen has one.
export const HeaderTitle = ({ title, note, leading, trailing, onPress, hint }: HeaderTitleProps) => {
  const name = (
    <>
      {leading}
      <View className="shrink">
        <Text role="heading" numberOfLines={1} maxFontSizeMultiplier={1.3} className={cn("font-display", note ? "text-sheet-title" : "text-screen-title tracking-[-0.4px]")}>
          {title}
        </Text>
        {!!note && (
          <Text numberOfLines={1} maxFontSizeMultiplier={1.3} className="-mt-0.5 text-row text-muted-foreground">
            {note}
          </Text>
        )}
      </View>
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
