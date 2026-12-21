import { Stack } from "expo-router";

import { stackOptions, tabRootOptions } from "@/lib/stackOptions";

import { AreaGate } from "@/components/AreaGate";

export const unstable_settings = { initialRouteName: "index" };

export default function BoardLayout() {
  return (
    <AreaGate area="tickets">
      <Stack
        screenOptions={stackOptions}
      >
        <Stack.Screen name="index" options={{ ...tabRootOptions, title: "Board" }} />
        <Stack.Screen name="ticket/[id]" options={{ title: "" }} />
        <Stack.Screen name="run/[id]" options={{ title: "" }} />
        <Stack.Screen name="project/[id]" options={{ title: "Project settings" }} />
        <Stack.Screen name="releases/[projectId]" options={{ title: "Releases" }} />
        <Stack.Screen name="release/[id]" options={{ title: "Release" }} />
        <Stack.Screen name="repos/[projectId]" options={{ title: "Repositories" }} />
        <Stack.Screen name="findings/[projectId]" options={{ title: "Secret findings" }} />
      </Stack>
    </AreaGate>
  );
}
