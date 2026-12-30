import { useLocalSearchParams, useRouter } from "expo-router";
import { useEffect } from "react";
import { View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { Orbit } from "@/components/Orbit";
import { Button } from "@/components/ui/button";
import { QrCode } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";

type ConnectParams = {
  host?: string;
  code?: string;
};

// The first thing anyone sees: the mark, large and turning, one line of what to do, one act.
export const ConnectScreen = () => {
  const { host, code } = useLocalSearchParams<ConnectParams>();
  const router = useRouter();
  const insets = useSafeAreaInsets();

  // Pushed and not redirected to, so Back from a code that fails leads here, to the scanner.
  useEffect(() => {
    if (host && code) router.push({ pathname: "/connect/manual", params: { host, code, auto: "1" } });
  }, [router, host, code]);

  return (
    <View style={{ paddingTop: insets.top, paddingBottom: insets.bottom + 16 }} className="flex-1 bg-background">
      <View className="flex-1 items-center justify-center">
        <Orbit size={196} live />
      </View>
      <View className="gap-7 px-6">
        <View className="gap-3">
          <Text role="heading" className="font-display text-connect-headline tracking-[-1.2px]">
            Connect this phone to Nexul
          </Text>
          <Text className="text-body text-muted-foreground">
            On the web, open Your settings, Security, Connect a device and show the code. This phone signs in as you.
          </Text>
        </View>
        <View className="gap-2">
          <Button size="lg" onPress={() => router.push("/connect/scan")}>
            <Icon as={QrCode} className="size-5" />
            <Text>Scan the code</Text>
          </Button>
          <Button size="lg" variant="ghost" onPress={() => router.push("/connect/manual")}>
            <Text>Enter it by hand</Text>
          </Button>
        </View>
      </View>
    </View>
  );
};
