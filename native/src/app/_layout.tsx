import "@/global.css";

import { QueryClientProvider, focusManager } from "@tanstack/react-query";
import { ThemeProvider } from "expo-router/react-navigation";
import * as SplashScreen from "expo-splash-screen";
import { StatusBar } from "expo-status-bar";
import { useEffect } from "react";
import { AppState, type AppStateStatus } from "react-native";
import { GestureHandlerRootView } from "react-native-gesture-handler";

import { RootNavigator } from "@/components/RootNavigator";
import { useNavigationTheme } from "@/hooks/useNavigationTheme";
import { queryClient } from "@/lib/queryClient";
import { usePushNotificationRouting } from "@/push/usePushNotificationRouting";
import { usePushRegistration } from "@/push/usePushRegistration";

export { ErrorBoundary } from "expo-router";

// The first screen is drawn from what the phone kept, so the splash has nothing left to cover while it fades.
SplashScreen.setOptions({ duration: 140, fade: true });

const onAppStateChange = (status: AppStateStatus) => focusManager.setFocused(status === "active");

export default function RootLayout() {
  const navigationTheme = useNavigationTheme();
  usePushRegistration();
  usePushNotificationRouting();

  useEffect(() => {
    const subscription = AppState.addEventListener("change", onAppStateChange);
    return () => subscription.remove();
  }, []);

  return (
    <GestureHandlerRootView style={{ flex: 1 }}>
      <QueryClientProvider client={queryClient}>
        <ThemeProvider value={navigationTheme}>
          <StatusBar style="auto" />
          <RootNavigator />
        </ThemeProvider>
      </QueryClientProvider>
    </GestureHandlerRootView>
  );
}
