import { useEffect, useRef, useState } from "react";
import { Pressable, ScrollView, type LayoutRectangle } from "react-native";
import Animated, { useAnimatedStyle, useSharedValue, withSpring } from "react-native-reanimated";

import { Text } from "@/components/ui/text";
import { haptics } from "@/lib/haptics";
import { settle } from "@/lib/motion";
import { cn } from "@/lib/utils";

export interface Segment<T extends string> {
  value: T;
  label: string;
  count?: number | undefined;
  // Read out where the short label alone doesn't say it.
  name?: string;
  // The whole of what is read out, where the count needs words of its own.
  spoken?: string | undefined;
}

interface SegmentsProps<T extends string> {
  segments: Segment<T>[];
  value: T;
  onChange: (value: T) => void;
  label: string;
  className?: string;
}

// Ways to look at the same list, side by side; the pill slides to the one in force.
export const Segments = <T extends string>({ segments, value, onChange, label, className }: SegmentsProps<T>) => {
  const [boxes, setBoxes] = useState<Record<string, LayoutRectangle>>({});
  const scroller = useRef<ScrollView>(null);
  const box = boxes[value];
  const placed = useRef(false);
  const x = useSharedValue(0);
  const width = useSharedValue(0);

  useEffect(() => {
    if (!box) return;
    const to = (target: number) => (placed.current ? withSpring(target, settle) : target);
    x.set(to(box.x));
    width.set(to(box.width));
    if (placed.current) scroller.current?.scrollTo({ x: Math.max(0, box.x - 72), animated: true });
    placed.current = true;
  }, [box, x, width]);

  const pill = useAnimatedStyle(() => ({ width: width.get(), transform: [{ translateX: x.get() }] }));
  return (
    <ScrollView
      ref={scroller}
      horizontal
      role="tablist"
      aria-label={label}
      showsHorizontalScrollIndicator={false}
      fadingEdgeLength={{ start: 0, end: 28 }}
      className={cn("-mb-8 -mt-8 grow-0", className)}
      // Room for the pill's shadow, which the scroller would cut; the margins give it back.
      contentContainerClassName="pb-10 pl-3 pr-7 pt-9"
    >
      <Animated.View style={[{ position: "absolute", left: 0, top: 40, height: 36 }, pill]} className="rounded-full bg-float shadow-float" />
      {segments.map((segment) => {
        const on = segment.value === value;
        return (
          <Pressable
            key={segment.value}
            role="tab"
            aria-selected={on}
            aria-label={segment.spoken ?? [segment.name ?? segment.label, segment.count].filter((part) => part !== undefined).join(", ")}
            onLayout={(e) => {
              const { layout } = e.nativeEvent;
              setBoxes((now) => ({ ...now, [segment.value]: layout }));
            }}
            onPress={() => {
              if (on) return;
              haptics.selection();
              onChange(segment.value);
            }}
            className="h-11 flex-row items-center gap-1.5 rounded-full px-3.5"
          >
            <Text className={cn("text-label font-medium", !on && "text-muted-foreground")}>{segment.label}</Text>
            {segment.count !== undefined && <Text className="text-row tabular-nums text-muted-foreground">{segment.count}</Text>}
          </Pressable>
        );
      })}
    </ScrollView>
  );
};
