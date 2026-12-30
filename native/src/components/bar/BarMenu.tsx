import { usePathname, useRouter, type Href } from "expo-router";
import { Pressable, ScrollView, StyleSheet, useWindowDimensions, View } from "react-native";
import Animated, { FadeIn, FadeOut, withSpring, withTiming } from "react-native-reanimated";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { useCSSVariable } from "uniwind";

import { BAR_HEIGHT } from "@/components/bar/barSpace";
import { useOpenDestination, type Destination } from "@/components/bar/destinations";
import { SeededTile } from "@/components/SeededTile";
import { FLOAT } from "@/components/ui/capsule";
import { AllFilled, ChevronsUpDown, LayoutGrid, Search, Settings, type Glyph } from "@/components/ui/glyphs";
import { Text } from "@/components/ui/text";
import { useSelectedWorkspace } from "@/hooks/WorkspaceHooks";
import { ease, settle } from "@/lib/motion";
import { cn } from "@/lib/utils";

interface BarMenuProps {
  bottom: number;
  // What it leaves free at the right, for the Now mark.
  inset: number;
  work: Destination[];
  admin: Destination[];
  onClose: () => void;
}

// Grows out of the bar, from its bottom edge; goes back the same way, faster.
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
  onPress: () => void;
}

const Entry = ({ icon: Icon, label, selected = false, onPress }: EntryProps) => {
  const [foreground] = useCSSVariable(["--color-foreground"]);
  return (
    <Pressable
      role="menuitem"
      aria-selected={selected}
      aria-label={label}
      onPress={onPress}
      className={cn("min-h-12 flex-row items-center gap-3 rounded-full px-3.5 active:bg-accent", selected && "bg-float-selected")}
    >
      <Icon size={21} color={String(foreground)} />
      <Text numberOfLines={1} className="min-w-0 flex-1 text-body font-medium">
        {label}
      </Text>
    </Pressable>
  );
};

// The bar grown up. Its foot is the bar itself, so here stands what that has no room for: the workspace, search and
// settings, then where the team works, and All for the rest.
export const BarMenu = ({ bottom, inset, work, admin, onClose }: BarMenuProps) => {
  const router = useRouter();
  const insets = useSafeAreaInsets();
  const { height } = useWindowDimensions();
  const workspace = useSelectedWorkspace();
  const place = useOpenDestination([...work, ...admin]);
  const atAll = usePathname() === "/more";
  const [muted, foreground] = useCSSVariable(["--color-muted-foreground", "--color-foreground"]);
  const go = (href: Href) => () => {
    onClose();
    router.navigate(href);
  };
  return (
    <View accessibilityViewIsModal style={StyleSheet.absoluteFill}>
      <Animated.View entering={FadeIn.duration(160)} exiting={FadeOut.duration(140)} style={StyleSheet.absoluteFill}>
        <Pressable role="button" aria-label="Close the menu" onPress={onClose} className="flex-1 bg-scrim" />
      </Animated.View>
      <Animated.View
        entering={grow}
        exiting={shrink}
        role="menu"
        style={{ position: "absolute", left: 16, right: 16 + inset, bottom, paddingBottom: BAR_HEIGHT, maxHeight: height - insets.top - bottom - 24, transformOrigin: "bottom" }}
        className={cn("overflow-hidden rounded-2xl", FLOAT)}
      >
        <ScrollView bounces={false} contentContainerClassName="p-2" className="border-b border-border">
          <View className="flex-row items-center pb-1.5">
            <Pressable role="button" aria-label={`${workspace?.name ?? "Workspace"}, switch workspace`} onPress={go("/more/settings/workspace")} className="min-h-12 min-w-0 flex-1 flex-row items-center gap-3 rounded-full px-3.5 active:bg-accent">
              <SeededTile seed={workspace?.id ?? ""} className="size-[21px] rounded-sm">
                <Text maxFontSizeMultiplier={1} className="text-micro font-semibold text-white">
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
          {work.map((d) => (
            <Entry key={d.href} icon={place?.href === d.href && d.on ? d.on : d.icon} label={d.label} selected={place?.href === d.href} onPress={go(d.href)} />
          ))}
          <Entry icon={atAll ? AllFilled : LayoutGrid} label="All" selected={atAll} onPress={go("/more")} />
        </ScrollView>
      </Animated.View>
    </View>
  );
};
