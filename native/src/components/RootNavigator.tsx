import { Stack } from "expo-router";
import { useEffect } from "react";

import { VersionGate } from "@/components/connect/VersionGate";
import { readsPerScreen } from "@/components/screen/ScreenReads";
import { useFetchMe, useReportTimezone } from "@/hooks/AuthHooks";
import { useLiveEvents } from "@/hooks/useLiveEvents";
import { sheetOptions } from "@/lib/sheetOptions";
import { startClock } from "@/stores/clockStore";
import { useSessionStore } from "@/stores/sessionStore";

export const RootNavigator = () => {
  const signedIn = useSessionStore((s) => s.signedIn);
  useFetchMe(signedIn);
  useReportTimezone(signedIn);
  useLiveEvents();
  useEffect(startClock, []);

  return (
    <VersionGate>
      {/* Sheets sit on this stack, above the tabs, so the dimmed backdrop covers the tab bar too. */}
      <Stack screenOptions={{ headerShown: false }} screenLayout={readsPerScreen}>
        <Stack.Protected guard={signedIn}>
          <Stack.Screen name="index" />
          <Stack.Screen name="(tabs)" />
          <Stack.Screen name="image" options={{ presentation: "fullScreenModal", animation: "fade" }} />
          <Stack.Screen name="(sheets)/now" options={sheetOptions} />
          <Stack.Screen name="(sheets)/run-details" options={sheetOptions} />
          <Stack.Screen name="(sheets)/board/actions" options={sheetOptions} />
          <Stack.Screen name="(sheets)/board/ticket-actions" options={sheetOptions} />
          <Stack.Screen name="(sheets)/board/ticket-plays" options={sheetOptions} />
          <Stack.Screen name="(sheets)/board/failure-label" options={sheetOptions} />
          <Stack.Screen name="(sheets)/board/priority-picker" options={sheetOptions} />
          <Stack.Screen name="(sheets)/board/agent-picker" options={sheetOptions} />
          <Stack.Screen name="(sheets)/board/project-picker" options={sheetOptions} />
          <Stack.Screen name="(sheets)/board/view-picker" options={sheetOptions} />
          <Stack.Screen name="(sheets)/board/merge" options={sheetOptions} />
          <Stack.Screen name="(sheets)/board/dismiss-finding" options={sheetOptions} />
          <Stack.Screen name="(sheets)/board/run-play" options={sheetOptions} />
          <Stack.Screen name="(sheets)/board/status-picker" options={sheetOptions} />
          <Stack.Screen name="(sheets)/chat/agent-computer" options={sheetOptions} />
          <Stack.Screen name="(sheets)/chat/message-actions" options={sheetOptions} />
          <Stack.Screen name="(sheets)/chat/message-ticket" options={sheetOptions} />
          <Stack.Screen name="(sheets)/chat/schedule" options={sheetOptions} />
          <Stack.Screen name="(sheets)/chat/scheduled" options={sheetOptions} />
          <Stack.Screen name="(sheets)/chat/thread-menu" options={sheetOptions} />
          <Stack.Screen name="(sheets)/deploys/cancel" options={sheetOptions} />
          <Stack.Screen name="(sheets)/deploys/redeploy" options={sheetOptions} />
          <Stack.Screen name="(sheets)/deploys/run-play" options={sheetOptions} />
          <Stack.Screen name="(sheets)/deploys/stack-actions" options={sheetOptions} />
          <Stack.Screen name="(sheets)/deploys/stack-logs" options={sheetOptions} />
          <Stack.Screen name="(sheets)/more/calendar/subscribe" options={sheetOptions} />
          <Stack.Screen name="(sheets)/more/docs/menu" options={sheetOptions} />
          <Stack.Screen name="(sheets)/more/docs/pick-project" options={sheetOptions} />
          <Stack.Screen name="(sheets)/more/docs/purge" options={sheetOptions} />
          <Stack.Screen name="(sheets)/more/docs/report" options={sheetOptions} />
          <Stack.Screen name="(sheets)/more/docs/share" options={sheetOptions} />
          <Stack.Screen name="(sheets)/more/docs/run-play" options={sheetOptions} />
          <Stack.Screen name="(sheets)/more/settings/appearance" options={sheetOptions} />
          <Stack.Screen name="(sheets)/more/settings/missed-mail" options={sheetOptions} />
          <Stack.Screen name="(sheets)/more/settings/workspace" options={sheetOptions} />
          <Stack.Screen name="(sheets)/more/settings/sign-out" options={sheetOptions} />
        </Stack.Protected>
        <Stack.Protected guard={!signedIn}>
          <Stack.Screen name="connect" />
        </Stack.Protected>
      </Stack>
    </VersionGate>
  );
};
