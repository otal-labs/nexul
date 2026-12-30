import type { NativeStackNavigationOptions } from "expo-router/native-stack";

// Header hidden: Android sheets never show it, and a live one crashes react-native-screens on a theme change mid-dismiss.
export const sheetOptions: NativeStackNavigationOptions = {
  presentation: "formSheet",
  headerShown: false,
  sheetAllowedDetents: "fitToContents",
  // SheetBody draws the panel, floating in from the edges, so the platform's own sheet is only the clear thing that moves.
  contentStyle: { backgroundColor: "transparent" },
  sheetElevation: 0,
  sheetGrabberVisible: true,
};
