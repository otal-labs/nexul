import { useContext, useRef } from "react";
import { View, type LayoutChangeEvent } from "react-native";
import Animated, { FadeIn, useAnimatedStyle } from "react-native-reanimated";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { useCSSVariable } from "uniwind";

import { BoardDragContext, useLifted, type Rect } from "@/components/board/boardDrag";
import { SectionHead } from "@/components/SectionHead";
import { StatusGlyph } from "@/components/StatusGlyph";
import { FLOAT } from "@/components/ui/capsule";
import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";
import type { BoardStatus } from "@/models/Status";

const DropTarget = ({ status, index, current }: { status: BoardStatus; index: number; current: boolean }) => {
  const drag = useContext(BoardDragContext);
  const [brand] = useCSSVariable(["--color-brand"]);
  const hovered = drag?.hovered;
  const edge = String(brand);
  // The column under the finger is the selection, so it takes the ember edge and grows a little toward the finger.
  const style = useAnimatedStyle(() => {
    const on = hovered?.get() === index;
    return { borderColor: on ? edge : "transparent", transform: [{ scale: on ? 1.04 : 1 }] };
  });
  return (
    <Animated.View style={style} className={cn("min-h-12 flex-row items-center gap-2 rounded-full border-2 bg-secondary pl-3 pr-4", current && "opacity-50")}>
      <StatusGlyph kind={status.kind} />
      <Text className="text-label font-medium">{status.name}</Text>
    </Animated.View>
  );
};

// The columns as drop targets in a floating panel, in the bar's place while a card is held; it fades in with the pick-up, so
// the targets are measured where they rest.
export const BoardDropBar = () => {
  const drag = useContext(BoardDragContext);
  const insets = useSafeAreaInsets();
  const rects = useRef<Rect[]>([]);
  const heldStatus = useLifted(drag, (held) => held?.ticket.status);
  if (!drag) return null;
  const { statuses, targets } = drag;

  const onChip = (i: number) => (e: LayoutChangeEvent) => {
    e.target.measureInWindow((x, y, width, height) => {
      rects.current[i] = { x, y, width, height };
      targets.set([...rects.current]);
    });
  };

  return (
    <Animated.View entering={FadeIn.duration(150)} pointerEvents="box-none" className="absolute inset-x-0 bottom-0">
      <View pointerEvents="none" className="absolute inset-x-0 -top-8 bottom-0 bg-linear-to-t from-background from-55% to-background/0" />
      <View style={{ marginBottom: insets.bottom + 8 }} className={cn("mx-4 rounded-2xl pb-4 pt-1", FLOAT)}>
      <SectionHead>Move to</SectionHead>
      <View className="flex-row flex-wrap gap-2 px-4">
        {statuses.map((status, i) => (
          <View key={status.id} onLayout={onChip(i)}>
            <DropTarget status={status} index={i} current={status.id === heldStatus} />
          </View>
        ))}
      </View>
      </View>
    </Animated.View>
  );
};
