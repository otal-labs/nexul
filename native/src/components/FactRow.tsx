import type { ReactNode } from "react";
import { View } from "react-native";

import { Text } from "@/components/ui/text";

interface FactRowProps {
  label: string;
  children: ReactNode;
}

// One property inside a well that has no chip of its own: a muted label on the left, the value on the right.
export const FactRow = ({ label, children }: FactRowProps) => (
  <View className={"min-h-12 flex-row items-center gap-3 px-4 py-2"}>
    <Text className="min-w-24 shrink-0 text-label text-muted-foreground">{label}</Text>
    <View className="min-w-0 flex-1 flex-row items-center justify-end gap-2">{children}</View>
  </View>
);
