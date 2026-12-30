import { usePathname } from "expo-router";
import type { BottomTabBarProps } from "expo-router/js-tabs";
import { useEffect, useState } from "react";
import { BackHandler, Keyboard, Pressable, StyleSheet, View, type LayoutChangeEvent } from "react-native";
import Animated, { useAnimatedStyle, useDerivedValue, withSpring, withTiming } from "react-native-reanimated";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { useCSSVariable } from "uniwind";

import { BarMenu } from "@/components/bar/BarMenu";
import { BAR_HEIGHT, useBarStore } from "@/components/bar/barSpace";
import { useDestinations, useOpenDestination } from "@/components/bar/destinations";
import { NowOrb } from "@/components/bar/NowOrb";
import { DnsTrialBanner } from "@/components/DnsTrialBanner";
import { OfflineBanner } from "@/components/OfflineBanner";
import { FLOAT } from "@/components/ui/capsule";
import {
  AllFilled, BoardBar, BoardFilled, ChatBar, ChatFilled, ChevronsUpDown, DeploysBar, DeploysFilled, InboxBar, InboxFilled, SettingsFilled, type Glyph,
} from "@/components/ui/glyphs";
import { useFetchUnreadCount } from "@/hooks/NotificationHooks";
import { useAreaAccess } from "@/hooks/WorkspaceHooks";
import { settle } from "@/lib/motion";
import { cn } from "@/lib/utils";

const PAD = 4;

const TABS: Record<string, { label: string; icon: Glyph; on: Glyph }> = {
  inbox: { label: "Inbox", icon: InboxBar, on: InboxFilled },
  chat: { label: "Chat", icon: ChatBar, on: ChatFilled },
  board: { label: "Board", icon: BoardBar, on: BoardFilled },
  deploys: { label: "Deploys", icon: DeploysBar, on: DeploysFilled },
};

// Four places and a switch, then the Now mark. The switch opens the bar into the menu of everything else.
export const FloatingBar = ({ state, navigation }: BottomTabBarProps) => {
  const insets = useSafeAreaInsets();
  const path = usePathname();
  // Open over the page it was opened on, so a notice or a link that moves the app leaves no menu behind.
  const [openOn, setOpenOn] = useState<string>();
  const open = openOn === path;
  const close = () => setOpenOn(undefined);
  const [width, setWidth] = useState(0);
  const hidden = useBarStore((s) => s.hiders > 0);
  const [foreground, soft] = useCSSVariable(["--color-foreground", "--color-muted-foreground"]);
  const { data: unread } = useFetchUnreadCount();
  const can = useAreaAccess();
  const showNow = can?.("plays") === true;
  const { work, admin } = useDestinations();
  const place = useOpenDestination([...work, ...admin]);
  const current = state.routes[state.index]?.name;
  const shown = state.routes.filter(({ name }) => (name !== "board" || can?.("tickets")) && (name !== "deploys" || can?.("stacks")));
  const slot = shown.length > 0 ? (width - PAD * 2) / shown.length : 0;
  const index = Math.max(0, shown.findIndex((route) => route.name === current));
  const x = useDerivedValue(() => withSpring(index * slot, settle), [index, slot]);
  const selection = useAnimatedStyle(() => ({ transform: [{ translateX: x.get() }] }));

  const fade = useAnimatedStyle(() => ({ opacity: withTiming(hidden ? 0 : 1, { duration: hidden ? 100 : 160 }) }), [hidden]);

  useEffect(() => {
    if (!open) return;
    const back = BackHandler.addEventListener("hardwareBackPress", () => {
      setOpenOn(undefined);
      return true;
    });
    return () => back.remove();
  }, [open]);

  const press = (name: string, key: string) => {
    if (name === "more") {
      Keyboard.dismiss();
      setOpenOn(open ? undefined : path);
      return;
    }
    close();
    const event = navigation.emit({ type: "tabPress", target: key, canPreventDefault: true });
    if (name !== current && !event.defaultPrevented) navigation.navigate(name);
  };

  const bottom = insets.bottom + 8;
  return (
    <View pointerEvents="box-none" style={StyleSheet.absoluteFill}>
      {!hidden && <View pointerEvents="none" style={{ height: bottom + BAR_HEIGHT + 50 }} className="absolute inset-x-0 bottom-0 bg-linear-to-t from-background from-72% to-background/0" />}
      {/* Under the bar, whose surface it takes over: the four places stay where they are, at its foot. */}
      {open && <BarMenu bottom={bottom} inset={showNow ? BAR_HEIGHT + 10 : 0} work={work} admin={admin} onClose={close} />}
      {/* Hidden and not unmounted: mounting it again on every way back sent its reads again. */}
      <Animated.View
        pointerEvents={hidden ? "none" : "box-none"}
        aria-hidden={hidden}
        importantForAccessibility={hidden ? "no-hide-descendants" : "auto"}
        style={[StyleSheet.absoluteFill, fade]}
        className="justify-end"
      >
        <View pointerEvents="box-none" style={{ paddingBottom: bottom }} className="gap-2 px-4">
          <OfflineBanner />
          <DnsTrialBanner />
          <View pointerEvents="box-none" className="flex-row gap-2.5">
            <View
              role="tablist"
              onLayout={(e: LayoutChangeEvent) => setWidth(e.nativeEvent.layout.width - 2)}
              style={{ height: BAR_HEIGHT, padding: PAD }}
              className="flex-1 flex-row"
            >
              {/* Faded and not taken off: Android squares a view whose fill comes back. */}
              <View style={{ opacity: open ? 0 : 1 }} className={cn("absolute inset-0 rounded-full", FLOAT)} />
              {slot > 0 && <Animated.View style={[{ position: "absolute", left: PAD, top: PAD, bottom: PAD, width: slot }, selection]} className="rounded-full bg-linear-to-b from-float-selected to-float-selected-low" />}
              {shown.map((route) => {
                const on = route.name === current;
                const tab = TABS[route.name];
                // Past the four, the switch wears the glyph of the place it opened, beside its own arrows.
                const Icon = (tab && (on ? tab.on : tab.icon)) || (on && (place?.on ?? place?.icon ?? (path.startsWith("/more/settings") ? SettingsFilled : AllFilled))) || ChevronsUpDown;
                const count = route.name === "inbox" ? (unread?.count ?? 0) : 0;
                return (
                  <Pressable
                    key={route.key}
                    role="tab"
                    aria-selected={on}
                    aria-expanded={route.name === "more" ? open : undefined}
                    aria-label={`${tab?.label ?? (on && place ? `${place.label}, open the menu` : "Menu")}${count > 0 ? `, ${count} unread` : ""}`}
                    onPress={() => press(route.name, route.key)}
                    onLongPress={() => setOpenOn(path)}
                    className="flex-1 flex-row items-center justify-center gap-0.5 rounded-full"
                  >
                    <Icon size={23} color={String(foreground)} />
                    {!tab && on && <ChevronsUpDown size={13} color={String(soft)} />}
                    {count > 0 && <View className="absolute left-1/2 top-2.5 ml-1 size-2.5 rounded-full border-2 border-float bg-brand" />}
                  </Pressable>
                );
              })}
            </View>
            {showNow && <NowOrb />}
          </View>
        </View>
      </Animated.View>
    </View>
  );
};
