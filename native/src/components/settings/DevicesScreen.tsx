import { useRouter } from "expo-router";
import { View } from "react-native";

import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenScroll } from "@/components/screen/Screen";
import { DeviceRow, deviceLabel } from "@/components/settings/DeviceRow";
import { Skeleton } from "@/components/Skeleton";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { useListSessions } from "@/hooks/SessionHooks";

// This phone first, then the rest; signing out everywhere else is confirmed in a sheet.
export const DevicesScreen = () => {
  const router = useRouter();
  const { data, error, isPending } = useListSessions();
  const others = data?.sessions.filter((session) => !session.current) ?? [];

  return (
    <Screen title="Devices">
      <ScreenScroll>
        <RecordTitle title="Devices" meta="Where you're signed in" />
        {isPending && <Skeleton message="Loading devices" rows={3} mark={21} sub />}
        {error && <ErrorDisplay error={error} />}
        {data && (
          <View className="gap-3.5 px-4">
            <Well>
              {data.sessions
                .filter((session) => session.current)
                .map((session) => (
                  <DeviceRow key={session.id} session={session} />
                ))}
            </Well>
            {others.length === 0 && <EmptyRow message="No other devices are signed in." />}
            {others.length > 0 && (
              <Well title="Other devices" trailing={String(others.length)}>
                {others.map((session) => (
                  <DeviceRow
                    key={session.id}
                    session={session}
                    onSignOut={() => router.push({ pathname: "/more/settings/sign-out", params: { mode: "device", id: session.id, label: deviceLabel(session) } })}
                  />
                ))}
              </Well>
            )}
            <Button
              variant="outline"
              disabled={others.length === 0}
              accessibilityHint="Everything except this phone will need to sign in again."
              onPress={() => router.push({ pathname: "/more/settings/sign-out", params: { mode: "others" } })}
            >
              <Text className={others.length === 0 ? "text-muted-foreground" : "text-destructive"}>Sign out everywhere else</Text>
            </Button>
          </View>
        )}
      </ScreenScroll>
    </Screen>
  );
};
