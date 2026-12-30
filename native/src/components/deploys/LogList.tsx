import { LegendList, type LegendListRef, type NativeScrollEvent, type NativeSyntheticEvent } from "@legendapp/list/react-native";
import { useRef, type ReactElement } from "react";
import { Pressable, View } from "react-native";

import { useScreenSpace } from "@/components/screen/Screen";
import { FLOAT } from "@/components/ui/capsule";
import { ArrowDown } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

// Within this many points of the bottom still counts as following the tail.
const FOLLOW_SLACK = 48;

interface LogListProps<Line> {
  lines: Line[];
  keyOf: (line: Line) => string;
  renderLine: (info: { item: Line }) => ReactElement;
  following: boolean;
  onFollowing: (following: boolean) => void;
  // What the first line starts under: the screen's header where the log fills it.
  top?: number;
}

// A log from edge to edge that opens on its newest line and stays with it until the reader scrolls up.
export const LogList = <Line,>({ lines, keyOf, renderLine, following, onFollowing, top = 8 }: LogListProps<Line>) => {
  const { bottom } = useScreenSpace();
  const list = useRef<LegendListRef>(null);

  const onScroll = ({ nativeEvent }: NativeSyntheticEvent<NativeScrollEvent>) => {
    const { contentOffset, contentSize, layoutMeasurement } = nativeEvent;
    onFollowing(contentSize.height - contentOffset.y - layoutMeasurement.height < FOLLOW_SLACK);
  };
  const jump = () => {
    void list.current?.scrollToEnd({ animated: true });
    onFollowing(true);
  };

  return (
    <View className="flex-1 bg-surface-2">
      <LegendList
        ref={list}
        className="flex-1"
        data={lines}
        keyExtractor={keyOf}
        renderItem={renderLine}
        estimatedItemSize={20}
        onScroll={onScroll}
        recycleItems
        initialScrollAtEnd
        alignItemsAtEnd
        maintainScrollAtEnd
        maintainVisibleContentPosition
        contentContainerStyle={{ paddingTop: top, paddingBottom: bottom }}
      />
      {!following && (
        <Pressable
          role="button"
          onPress={jump}
          style={{ bottom }}
          className={cn("absolute min-h-11 flex-row items-center gap-1.5 self-center rounded-full pl-3.5 pr-4 active:opacity-80", FLOAT)}
        >
          <Icon as={ArrowDown} className="size-4 text-muted-foreground" />
          <Text className="text-label font-medium">Jump to newest</Text>
        </Pressable>
      )}
    </View>
  );
};
