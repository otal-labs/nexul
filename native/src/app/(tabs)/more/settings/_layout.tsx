import { Stack } from "expo-router";

import { stackOptions } from "@/lib/stackOptions";

export const unstable_settings = { initialRouteName: "index" };

export default function SettingsLayout() {
  return <Stack screenOptions={stackOptions} />;
}
