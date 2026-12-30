import type { ReactNode } from "react";
import { View } from "react-native";

import { SectionHead } from "@/components/SectionHead";
import { cn } from "@/lib/utils";

interface WellProps {
  title?: string | undefined;
  trailing?: ReactNode;
  children: ReactNode;
  className?: string;
}

// A group that belongs together, one step off the ground and never outlined; its name sits inside, above the rows.
export const Well = ({ title, trailing, children, className }: WellProps) => (
  <View className={cn("overflow-hidden rounded-xl bg-card py-1", className)}>
    {!!title && (
      <SectionHead className="px-4" trailing={trailing}>
        {title}
      </SectionHead>
    )}
    {children}
  </View>
);
