import { Tabs } from "expo-router";
import { useEffect } from "react";

import { FloatingBar } from "@/components/bar/FloatingBar";
import { loadNextScreens } from "@/components/nextScreens";
import { useAreaAccess, useEnsureWorkspaceSelected } from "@/hooks/WorkspaceHooks";

export const unstable_settings = { initialRouteName: "inbox" };

export default function TabsLayout() {
  useEnsureWorkspaceSelected();
  useEffect(() => loadNextScreens(), []);
  const can = useAreaAccess();
  // href null takes a tab's links away; it stays so until the viewer's permissions say it may be read.
  const hidden = { href: null };
  return (
    <Tabs tabBar={(props) => <FloatingBar {...props} />} backBehavior="history" screenOptions={{ headerShown: false }}>
      <Tabs.Screen name="inbox" options={{ title: "Inbox" }} />
      <Tabs.Screen name="chat" options={{ title: "Chat" }} />
      <Tabs.Screen name="board" options={{ title: "Board", ...(can?.("tickets") ? {} : hidden) }} />
      <Tabs.Screen name="deploys" options={{ title: "Deploys", ...(can?.("stacks") ? {} : hidden) }} />
      <Tabs.Screen name="more" options={{ title: "Menu" }} />
    </Tabs>
  );
}
