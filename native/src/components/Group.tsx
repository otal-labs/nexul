import type { ReactNode } from "react";
import { View } from "react-native";

import { SectionHead } from "@/components/SectionHead";
import { cn } from "@/lib/utils";

interface GroupProps {
  title?: string | undefined;
  trailing?: ReactNode;
  // The first on a screen has nothing above it to be told apart from.
  first?: boolean;
  children: ReactNode;
}

// Rows on the open ground, told from the group above by one full-width hairline; a well is for facts, not for lists.
export const Group = ({ title, trailing, first = false, children }: GroupProps) => (
  <View className={cn("py-1.5", !first && "border-t border-border")}>
    {!!title && <SectionHead trailing={trailing}>{title}</SectionHead>}
    {children}
  </View>
);
