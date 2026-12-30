import { View } from "react-native";
import Animated, { useAnimatedStyle } from "react-native-reanimated";

import { LOADER_DELAY_MS } from "@/components/LoadingDisplay";
import { useEntrance } from "@/lib/motion";
import { cn } from "@/lib/utils";

const TITLES = ["w-3/5", "w-2/5", "w-1/2", "w-2/3", "w-1/3", "w-3/5", "w-1/2", "w-2/5"];

const Bar = ({ className }: { className: string }) => <View className={cn("h-3 rounded-full bg-secondary", className)} />;

interface SkeletonProps {
  // What is on its way, for a screen reader.
  message: string;
  rows?: number;
  // The rows lead with a round mark this wide: 18 for a status glyph, 38 for a disc.
  mark?: number;
  // The rows have a second line.
  sub?: boolean;
  className?: string;
}

// The shape of a list whose first answer is on its way. Still, and held back, so a quick answer never flashes it.
export const Skeleton = ({ message, rows = 8, mark = 18, sub = false, className }: SkeletonProps) => {
  const shown = useEntrance(200, LOADER_DELAY_MS);
  const style = useAnimatedStyle(() => ({ opacity: shown.get() }));
  return (
    <Animated.View accessible role="progressbar" aria-label={message} style={style} className={cn("px-5", className)}>
      {Array.from({ length: rows }, (_, i) => (
        <View key={i} style={{ opacity: 1 - i / (rows + 1) }} className={cn("flex-row items-center gap-3", sub ? "h-[58px]" : "h-12")}>
          <View style={{ width: mark, height: mark }} className="rounded-full bg-secondary" />
          <View className="flex-1 gap-2">
            <Bar className={TITLES[i % TITLES.length] ?? "w-1/2"} />
            {sub && <Bar className="h-2.5 w-1/3" />}
          </View>
        </View>
      ))}
    </Animated.View>
  );
};

// A record on its way: its title, its chips and a paragraph.
export const RecordSkeleton = ({ message }: { message: string }) => {
  const shown = useEntrance(200, LOADER_DELAY_MS);
  const style = useAnimatedStyle(() => ({ opacity: shown.get() }));
  return (
    <Animated.View accessible role="progressbar" aria-label={message} style={style} className="gap-3 px-5 pt-2">
      <Bar className="h-2.5 w-16" />
      <Bar className="h-5 w-4/5" />
      <View className="-mx-2 mt-1 h-[52px] rounded-xl bg-card" />
      <Bar className="mt-3 w-full" />
      <Bar className="w-11/12" />
      <Bar className="w-3/5" />
    </Animated.View>
  );
};
