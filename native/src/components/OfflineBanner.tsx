import { onlineManager, useIsMutating } from "@tanstack/react-query";
import { useSyncExternalStore } from "react";
import { View } from "react-native";

import { FLOAT } from "@/components/ui/capsule";
import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

const subscribe = (onChange: () => void) => onlineManager.subscribe(onChange);
const getSnapshot = () => onlineManager.isOnline();

export const useIsOffline = () => !useSyncExternalStore(subscribe, getSnapshot);

// Changes made offline: each is sent when the connection returns, and none is stored, so closing the app drops them.
export const useUnsentChanges = () => useIsMutating({ predicate: (mutation) => mutation.state.isPaused });

export const OfflineBanner = () => {
  const offline = useIsOffline();
  const unsent = useUnsentChanges();

  if (!offline) return null;

  return (
    <View
      accessible
      role="alert"
      className={cn("min-h-9 flex-row items-center gap-2 self-center rounded-full px-4 py-1.5", FLOAT)}
    >
      <View className="size-2 rounded-full bg-warning-mark" />
      <Text numberOfLines={2} className="shrink text-row font-medium text-soft-foreground">
        {unsent === 0 && "Offline. Showing what was last read."}
        {unsent > 0 && `Offline. ${unsent} unsent ${unsent === 1 ? "change" : "changes"}, lost if app closes.`}
      </Text>
    </View>
  );
};
