import type { NativeStackNavigationOptions } from "expo-router/native-stack";

// Every stack's bar: flat on the canvas, the back arrow and a short Inter title; a screen's own title sits in its content.
export const stackOptions: NativeStackNavigationOptions = {
  // Until a screen names itself the bar is blank; without this it would show the route's file name.
  title: "",
  headerShadowVisible: false,
  headerTitleStyle: { fontFamily: "Inter", fontWeight: "600", fontSize: 16 },
};

// A tab's root draws its own header (ScreenHeader) under the status bar.
export const tabRootOptions: NativeStackNavigationOptions = { headerShown: false };
