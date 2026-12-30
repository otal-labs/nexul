import { useRouter } from "expo-router";
import { createContext, useCallback, useContext, useMemo, useRef, useState, type ReactNode } from "react";
import { ScrollView, View, type LayoutChangeEvent, type NativeScrollEvent, type NativeSyntheticEvent, type ScrollViewProps } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { BAR_CLEARANCE, BAR_HEIGHT } from "@/components/bar/barSpace";
import { useHideBar } from "@/components/bar/useHideBar";
import { DnsTrialBanner } from "@/components/DnsTrialBanner";
import { OfflineBanner } from "@/components/OfflineBanner";
import { HeaderTitle } from "@/components/screen/HeaderTitle";
import { Capsule, CapsuleButton } from "@/components/ui/capsule";
import { ChevronLeft } from "@/components/ui/glyphs";
import { Text } from "@/components/ui/text";

export const HEADER_HEIGHT = 56;
// How far a record's own title scrolls before the header takes it over.
const COLLAPSE_AT = 44;
const FOOTER_GAP = BAR_CLEARANCE - BAR_HEIGHT;

interface ScreenSpace {
  top: number;
  bottom: number;
  onScroll: (event: NativeSyntheticEvent<NativeScrollEvent>) => void;
}

const ScreenContext = createContext<ScreenSpace>({ top: 0, bottom: 0, onScroll: () => undefined });

interface ScreenProps {
  // Named in the header: always on a root, once the record's own title has scrolled under it on a pushed screen.
  title: string;
  // A tab's root: the title stands at the left and there is no way back to offer.
  root?: boolean;
  // Beside a root's title: the board's project mark and its switcher.
  leading?: ReactNode;
  trailing?: ReactNode;
  onTitlePress?: (() => void) | undefined;
  titleHint?: string | undefined;
  // CapsuleButtons, gathered in one capsule at the right.
  actions?: ReactNode;
  // Stands in the middle of the header from the start: a conversation's name.
  center?: ReactNode;
  // Floats at the bottom in the bar's place, which steps aside while the screen is open.
  footer?: ReactNode;
  children: ReactNode;
}

// Every screen: content from edge to edge, a header and a footer that float over it, and the room both need.
export const Screen = ({ title, root = false, leading, trailing, onTitlePress, titleHint, actions, center, footer, children }: ScreenProps) => {
  const insets = useSafeAreaInsets();
  const router = useRouter();
  const [collapsed, setCollapsed] = useState(false);
  const [footerHeight, setFooterHeight] = useState(BAR_HEIGHT);
  const past = useRef(false);
  useHideBar(!!footer);

  const onScroll = useCallback((event: NativeSyntheticEvent<NativeScrollEvent>) => {
    const now = event.nativeEvent.contentOffset.y > COLLAPSE_AT;
    if (now === past.current) return;
    past.current = now;
    setCollapsed(now);
  }, []);

  const top = insets.top + HEADER_HEIGHT;
  // A composer grows with its text, and what scrolls behind it makes the same room.
  const bottom = insets.bottom + (footer ? footerHeight + FOOTER_GAP : BAR_CLEARANCE);
  const space = useMemo(() => ({ top, bottom, onScroll }), [top, bottom, onScroll]);

  return (
    <View className="flex-1 bg-background">
      <ScreenContext value={space}>{children}</ScreenContext>
      <View pointerEvents="box-none" className="absolute inset-x-0 top-0">
        <View pointerEvents="none" style={{ height: top - 10 }} className="absolute inset-x-0 top-0 bg-background" />
        <View pointerEvents="none" style={{ top: top - 10 }} className="absolute inset-x-0 h-6 bg-linear-to-b from-background to-background/0" />
        <View pointerEvents="box-none" style={{ marginTop: insets.top, height: HEADER_HEIGHT }} className="flex-row items-center gap-2.5 px-4">
          {!root && (
            <Capsule>
              <CapsuleButton icon={ChevronLeft} label="Back" onPress={() => router.back()} />
            </Capsule>
          )}
          {root && (
            <HeaderTitle title={title} leading={leading} trailing={trailing} onPress={onTitlePress} hint={titleHint} />
          )}
          {!root && (
            <View pointerEvents="box-none" className="min-w-0 flex-1 items-center">
              {center}
              {!center && collapsed && (
                <Text numberOfLines={1} className="text-body font-semibold">
                  {title}
                </Text>
              )}
            </View>
          )}
          {!!actions && <Capsule>{actions}</Capsule>}
        </View>
      </View>
      {!!footer && (
        <View pointerEvents="box-none" className="absolute inset-x-0 bottom-0">
          <View pointerEvents="none" style={{ height: bottom + 24 }} className="absolute inset-x-0 bottom-0 bg-linear-to-t from-background from-30% to-background/0" />
          <View
            pointerEvents="box-none"
            onLayout={(e: LayoutChangeEvent) => setFooterHeight(Math.round(e.nativeEvent.layout.height))}
            style={{ marginBottom: insets.bottom + 8 }}
            className="gap-2 px-4"
          >
            <OfflineBanner />
            <DnsTrialBanner />
            <View pointerEvents="box-none" style={{ minHeight: BAR_HEIGHT }} className="flex-row items-center gap-2.5">
              {footer}
            </View>
          </View>
        </View>
      )}
    </View>
  );
};

// What a list needs to start under the header, end above the bar and tell the header it moved.
export const useScreenSpace = () => useContext(ScreenContext);

// Spread onto a LegendList or FlatList; a screen whose rows bleed to the edge passes its own horizontal padding.
export const useScreenList = () => {
  const { top, bottom, onScroll } = useScreenSpace();
  return useMemo(
    () => ({
      contentContainerStyle: { paddingTop: top, paddingBottom: bottom },
      scrollIndicatorInsets: { top, bottom },
      onScroll,
      scrollEventThrottle: 32,
      // A pull shows its spinner under the header, not behind it.
      progressViewOffset: top,
    }),
    [top, bottom, onScroll],
  );
};

export const ScreenScroll = ({ children, ...props }: ScrollViewProps) => {
  const { top, bottom, onScroll } = useScreenSpace();
  return (
    <ScrollView
      className="flex-1"
      contentContainerStyle={{ paddingTop: top, paddingBottom: bottom }}
      scrollIndicatorInsets={{ top, bottom }}
      onScroll={onScroll}
      scrollEventThrottle={32}
      keyboardShouldPersistTaps="handled"
      {...props}
    >
      {children}
    </ScrollView>
  );
};

// A state that fills a screen instead of a list: centred in what the header and the bar leave.
export const ScreenFill = ({ children }: { children: ReactNode }) => {
  const { top, bottom } = useScreenSpace();
  return (
    <View style={{ paddingTop: top, paddingBottom: bottom }} className="flex-1">
      {children}
    </View>
  );
};
