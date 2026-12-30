import { Pressable, View } from "react-native";

import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

interface AgendaRowProps {
  // Its hours, or "Due" for what lasts all day.
  time: string;
  title: string;
  sub?: string | undefined;
  // Called off: it stays, struck through, so nobody turns up to it.
  off?: boolean;
  onPress: () => void;
}

// One thing on a day: when at the left, in a column the eye runs down, then what.
export const AgendaRow = ({ time, title, sub, off = false, onPress }: AgendaRowProps) => (
  <Pressable role="button" onPress={onPress} className="min-h-12 flex-row items-center gap-3 px-5 py-2 active:bg-accent">
    <Text className="min-w-[84px] text-row tabular-nums text-muted-foreground">{time}</Text>
    <View className="min-w-0 flex-1">
      <Text numberOfLines={1} className={cn("text-body font-medium pr-0.5 tracking-[-0.2px]", off && "text-muted-foreground line-through")}>
        {title}
      </Text>
      {!!sub && (
        <Text numberOfLines={1} className="text-row text-muted-foreground">
          {sub}
        </Text>
      )}
    </View>
  </Pressable>
);
