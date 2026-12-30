import type { ReactNode } from "react";
import { View } from "react-native";

import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

interface SectionHeadProps {
  children: string;
  // A count, or one small action, at the right.
  trailing?: ReactNode;
  // Not the first on its screen: a full-width hairline parts it from the group above.
  ruled?: boolean;
  className?: string;
}

// The quiet name over a group of rows. No capitals, no mono: weight and grey do the work.
export const SectionHead = ({ children, trailing, ruled = false, className }: SectionHeadProps) => (
  <View className={cn("min-h-10 flex-row items-center justify-between gap-3 px-5", ruled && "mt-2 border-t border-border pt-1", className)}>
    <Text role="heading" numberOfLines={1} className="shrink text-label font-medium text-muted-foreground">
      {children}
    </Text>
    {typeof trailing === "string" && <Text className="text-label tabular-nums text-muted-foreground">{trailing}</Text>}
    {typeof trailing !== "string" && trailing}
  </View>
);
