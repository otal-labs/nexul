import { useRouter, type Href } from "expo-router";
import { Pressable, ScrollView, StyleSheet, useWindowDimensions, View } from "react-native";
import Animated, { FadeIn, FadeOut, withSpring, withTiming } from "react-native-reanimated";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { useCSSVariable } from "uniwind";

import { useOpenDestination, type Destination } from "@/components/bar/destinations";
import { SeededTile } from "@/components/SeededTile";
import { FLOAT } from "@/components/ui/capsule";
import { ChevronsUpDown, Inbox, LayoutGrid, MessageSquare, Rocket, Search, Settings, SquareKanban, type Glyph } from "@/components/ui/glyphs";
import { Text } from "@/components/ui/text";
import { useAreaAccess, useSelectedWorkspace } from "@/hooks/WorkspaceHooks";
import { ease, settle } from "@/lib/motion";
import { cn } from "@/lib/utils";

interface BarMenuProps {
  bottom: number;
  // What it leaves free at the right, for the Now mark.
  inset: number;
  current: string | undefined;
  work: Destination[];
  admin: Destination[];
  unread: number;
  onClose: () => void;
}

// Grows out of the bar it covers, from its bottom edge; goes back the same way, faster.
const grow = () => {
  "worklet";
  return {
    initialValues: { opacity: 0, transform: [{ translateY: 26 }, { scale: 0.92 }] },
    animations: { opacity: withTiming(1, { duration: 120, easing: ease.out }), transform: [{ translateY: withSpring(0, settle) }, { scale: withSpring(1, settle) }] },
  };
};
const shrink = () => {
  "worklet";
  return {
    initialValues: { opacity: 1, transform: [{ translateY: 0 }, { scale: 1 }] },
    animations: {
      opacity: withTiming(0, { duration: 130, easing: ease.standard }),
      transform: [{ translateY: withTiming(20, { duration: 150, easing: ease.standard }) }, { scale: withTiming(0.94, { duration: 150, easing: ease.standard }) }],
    },
  };
};

interface EntryProps {
  icon: Glyph;
  label: string;
  selected?: boolean;
  count?: number;
  half?: boolean;
  onPress: () => void;
}

const Entry = ({ icon: Icon, label, selected = false, count = 0, half = false, onPress }: EntryProps) => {
  const [foreground] = useCSSVariable(["--color-foreground"]);
  return (
    <Pressable
      role="menuitem"
      aria-selected={selected}
      aria-label={count > 0 ? `${label}, ${count} unread` : label}
      onPress={onPress}
      className={cn("min-h-12 flex-row items-center gap-3 rounded-full px-3.5 active:bg-accent", half && "w-1/2", selected && "bg-float-selected")}
    >
      <Icon size={21} color={String(foreground)} />
      <Text numberOfLines={1} className={cn("min-w-0 flex-1 font-medium", half ? "text-label" : "text-body")}>
        {label}
      </Text>
      {count > 0 && (
        <Text className="h-[22px] min-w-[22px] overflow-hidden rounded-full bg-brand px-1.5 text-center text-micro font-semibold leading-[22px] text-brand-foreground">
          {count > 99 ? "99+" : count}
        </Text>
      )}
    </Pressable>
  );
};

// The bar opened up: the workspace, the four places by name, then everything the viewer may open.
export const BarMenu = ({ bottom, inset, current, work, admin, unread, onClose }: BarMenuProps) => {
  const router = useRouter();
  const insets = useSafeAreaInsets();
  const { height } = useWindowDimensions();
  const workspace = useSelectedWorkspace();
  const can = useAreaAccess();
  const place = useOpenDestination([...work, ...admin]);
  const [muted, foreground] = useCSSVariable(["--color-muted-foreground", "--color-foreground"]);
  const go = (href: Href) => () => {
    onClose();
    router.navigate(href);
  };
  return (
    <View accessibilityViewIsModal style={StyleSheet.absoluteFill}>
      <Animated.View entering={FadeIn.duration(140)} exiting={FadeOut.duration(140)} style={StyleSheet.absoluteFill}>
        <Pressable role="button" aria-label="Close the menu" onPress={onClose} className="flex-1 bg-scrim" />
      </Animated.View>
      <Animated.View
        entering={grow}
        exiting={shrink}
        role="menu"
        style={{ position: "absolute", left: 16, right: 16 + inset, bottom, maxHeight: height - insets.top - bottom - 24, transformOrigin: "bottom" }}
        className={cn("overflow-hidden rounded-2xl", FLOAT)}
      >
        <ScrollView bounces={false} contentContainerClassName="p-2">
          <View className="flex-row items-center pb-1.5 pl-2">
            <Pressable role="button" aria-label={`${workspace?.name ?? "Workspace"}, switch workspace`} onPress={go("/more/settings/workspace")} className="min-h-12 min-w-0 flex-1 flex-row items-center gap-2.5 rounded-full px-1.5 active:bg-accent">
              <SeededTile seed={workspace?.name ?? ""} className="size-7 rounded-md">
                <Text maxFontSizeMultiplier={1} className="text-row font-semibold text-white">
                  {(workspace?.name ?? "").slice(0, 1).toUpperCase()}
                </Text>
              </SeededTile>
              <Text numberOfLines={1} className="shrink text-body font-semibold">
                {workspace?.name}
              </Text>
              <ChevronsUpDown size={15} color={String(muted)} />
            </Pressable>
            <Pressable role="button" aria-label="Search" onPress={go("/more/search")} className="size-12 items-center justify-center rounded-full active:bg-accent">
              <Search size={21} color={String(foreground)} />
            </Pressable>
            <Pressable role="button" aria-label="Your settings" onPress={go("/more/settings")} className="size-12 items-center justify-center rounded-full active:bg-accent">
              <Settings size={21} color={String(foreground)} />
            </Pressable>
          </View>
          <Entry icon={Inbox} label="Inbox" count={unread} selected={current === "inbox"} onPress={go("/inbox")} />
          <Entry icon={MessageSquare} label="Chat" selected={current === "chat"} onPress={go("/chat")} />
          {can?.("tickets") && <Entry icon={SquareKanban} label="Board" selected={current === "board"} onPress={go("/board")} />}
          {can?.("stacks") && <Entry icon={Rocket} label="Deploys" selected={current === "deploys"} onPress={go("/deploys")} />}
          <View className="mx-3 my-1.5 h-px bg-border" />
          <View className="flex-row flex-wrap">
            {work.map((d) => (
              <Entry key={d.href} half icon={d.icon} label={d.label} selected={place?.href === d.href} onPress={go(d.href)} />
            ))}
            <Entry half icon={LayoutGrid} label="All" selected={current === "more" && !place} onPress={go("/more")} />
          </View>
        </ScrollView>
      </Animated.View>
    </View>
  );
};
