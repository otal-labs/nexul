import { Stack } from "expo-router";

import { readsPerScreen } from "@/components/screen/ScreenReads";
import { stackOptions } from "@/lib/stackOptions";

export const TabStack = () => <Stack screenOptions={stackOptions} screenLayout={readsPerScreen} />;
