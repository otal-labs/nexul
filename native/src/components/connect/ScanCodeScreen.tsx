import { CameraView, useCameraPermissions, type BarcodeScanningResult } from "expo-camera";
import { useRouter } from "expo-router";
import { useRef, useState } from "react";
import { View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Screen } from "@/components/screen/Screen";
import { Button } from "@/components/ui/button";
import { FLOAT } from "@/components/ui/capsule";
import { Text } from "@/components/ui/text";
import { parseConnectLink } from "@/lib/connectLink";
import { cn } from "@/lib/utils";

export const ScanCodeScreen = () => {
  const [permission, requestPermission] = useCameraPermissions();
  const router = useRouter();
  const insets = useSafeAreaInsets();
  const handled = useRef(false);
  const [rejected, setRejected] = useState(false);

  const onBarcodeScanned = ({ data }: BarcodeScanningResult) => {
    if (handled.current) return;
    const link = parseConnectLink(data);
    if (!link) {
      setRejected(true);
      return;
    }
    // The camera keeps reporting the same code every frame; only the first hit navigates.
    handled.current = true;
    router.replace({ pathname: "/connect/manual", params: { host: link.host, code: link.code, auto: "1" } });
  };

  return (
    <Screen title="Scan the code">
      {!permission && <LoadingDisplay />}
      {permission && !permission.granted && (
        <View className="flex-1 justify-center gap-5 px-6">
          <Text className="text-body text-muted-foreground">The camera reads the code shown on the Devices page. Nothing is recorded.</Text>
          <Button variant="outline" onPress={() => void requestPermission()}>
            <Text>Allow the camera</Text>
          </Button>
        </View>
      )}
      {permission?.granted && (
        <>
          <CameraView style={{ flex: 1 }} facing="back" barcodeScannerSettings={{ barcodeTypes: ["qr"] }} onBarcodeScanned={onBarcodeScanned} />
          <View className="absolute inset-x-0 items-center px-6" style={{ bottom: insets.bottom + 24 }}>
            <Text accessibilityLiveRegion="polite" className={cn("overflow-hidden rounded-full px-5 py-3 text-label font-medium", FLOAT)}>
              {rejected ? "That code is not a Nexul connect code." : "Point the camera at the QR code."}
            </Text>
          </View>
        </>
      )}
    </Screen>
  );
};
