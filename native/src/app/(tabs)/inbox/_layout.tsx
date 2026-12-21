import { Stack } from "expo-router";

import { stackOptions, tabRootOptions } from "@/lib/stackOptions";

export const unstable_settings = { initialRouteName: "index" };

export default function InboxLayout() {
  return (
    <Stack screenOptions={stackOptions}>
      <Stack.Screen name="index" options={{ ...tabRootOptions, title: "Inbox" }} />
      <Stack.Screen name="proposals/[projectId]" options={{ title: "" }} />
      <Stack.Screen name="shipped/[notice]" options={{ title: "" }} />
      <Stack.Screen name="approvals/[tokenId]" options={{ title: "" }} />
      <Stack.Screen name="run-caps/[notice]" options={{ title: "" }} />
    </Stack>
  );
}
