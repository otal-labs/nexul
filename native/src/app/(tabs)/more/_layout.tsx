import { Stack } from "expo-router";

import { stackOptions, tabRootOptions } from "@/lib/stackOptions";

export const unstable_settings = { initialRouteName: "index" };

// calendar/, docs/ and settings/ are stacks of their own that draw their own header, so this stack hides its bar over them.
export default function MoreLayout() {
  return (
    <Stack
      screenOptions={stackOptions}
    >
      <Stack.Screen name="index" options={{ ...tabRootOptions, title: "More" }} />
      <Stack.Screen name="search" options={{ title: "Search" }} />
      <Stack.Screen name="backups" options={{ title: "" }} />
      <Stack.Screen name="audit" options={{ title: "" }} />
      <Stack.Screen name="import" options={{ title: "" }} />
      <Stack.Screen name="access-review" options={{ title: "" }} />
      <Stack.Screen name="play-traces" options={{ title: "" }} />
      <Stack.Screen name="destinations/index" options={{ title: "" }} />
      <Stack.Screen name="destinations/[id]" options={{ title: "" }} />
      <Stack.Screen name="exports" options={{ title: "" }} />
      <Stack.Screen name="computers" options={{ title: "" }} />
      <Stack.Screen name="runners/index" options={{ title: "" }} />
      <Stack.Screen name="runners/machine/[id]" options={{ title: "" }} />
      <Stack.Screen name="memories/index" options={{ title: "" }} />
      <Stack.Screen name="memories/[id]" options={{ title: "" }} />
      <Stack.Screen name="plays/index" options={{ title: "" }} />
      <Stack.Screen name="plays/[id]" options={{ title: "" }} />
      <Stack.Screen name="runs/[id]" options={{ title: "" }} />
      <Stack.Screen name="automations/index" options={{ title: "" }} />
      <Stack.Screen name="automations/[id]/index" options={{ title: "" }} />
      <Stack.Screen name="automations/[id]/runs/[runId]" options={{ title: "" }} />
      <Stack.Screen name="calendar" options={{ headerShown: false }} />
      <Stack.Screen name="docs" options={{ headerShown: false }} />
      <Stack.Screen name="settings" options={{ headerShown: false }} />
    </Stack>
  );
}
