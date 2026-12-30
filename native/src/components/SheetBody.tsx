import type { ReactNode } from "react";
import { Platform, View, type ViewProps } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { cn } from "@/lib/utils";

interface SheetBodyProps extends Pick<ViewProps, "role"> {
  className?: string;
  children: ReactNode;
}

// A sheet's root: a panel that floats 8pt in from the screen's edges, with the grabber Android's form sheet lacks.
export const SheetBody = ({ className, role, children }: SheetBodyProps) => {
  const insets = useSafeAreaInsets();
  return (
    <View style={{ paddingBottom: Math.max(insets.bottom, 8) }} className="px-2">
      <View role={role} className={cn("overflow-hidden rounded-3xl border border-float-edge bg-popover pb-5", className)}>
        {Platform.OS === "android" && <View className="mt-2.5 h-[5px] w-9 self-center rounded-full bg-secondary" />}
        {children}
      </View>
    </View>
  );
};
