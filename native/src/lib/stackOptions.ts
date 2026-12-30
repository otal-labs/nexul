import type { NativeStackNavigationOptions } from "expo-router/native-stack";

// Every stack: Screen draws the header, the platform keeps the push, the back gesture and the back button.
export const stackOptions: NativeStackNavigationOptions = { headerShown: false, animation: "ios_from_right" };
