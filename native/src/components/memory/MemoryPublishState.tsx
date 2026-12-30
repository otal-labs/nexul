import { View } from "react-native";

import { memoryPublishState, type MemoryPublishFields } from "@nexul/client-core/memoryPublish";

import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

// Which copy agents read: a dot, amber while the saved text waits to be published, beside the web's words.
export const MemoryPublishState = ({ memory }: { memory: MemoryPublishFields }) => {
  const { label, waiting } = memoryPublishState(memory);
  return (
    <View accessible accessibilityLabel={label} className="flex-row items-center gap-2">
      <View className={cn("size-2 rounded-full", waiting ? "bg-warning-mark" : "bg-success")} />
      <Text className="shrink text-label text-muted-foreground">{label}</Text>
    </View>
  );
};
