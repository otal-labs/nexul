import { View } from "react-native";
import { BottomTabBar, type BottomTabBarProps } from "expo-router/js-tabs";

import { DnsTrialBanner } from "@/components/DnsTrialBanner";
import { OfflineBanner } from "@/components/OfflineBanner";

// Offline floats over the screens (the layout pads them by its fixed height); trials wrap to any height, so they grow the bar.
export const TabBar = (props: BottomTabBarProps) => (
  <View>
    <View className="absolute inset-x-0 bottom-full">
      <OfflineBanner />
    </View>
    <DnsTrialBanner />
    <BottomTabBar {...props} />
  </View>
);
