import { View } from "react-native";

import { Brain } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";

interface HandoffThoughtLineProps {
  text: string;
}

// A thought the helper summarised between its steps, muted and in italics so it never reads as something it said.
export const HandoffThoughtLine = ({ text }: HandoffThoughtLineProps) => (
  <View accessible aria-label={`Thought: ${text}`} className="flex-row items-start gap-2.5">
    <Icon as={Brain} className="mt-0.5 size-4 text-muted-foreground" />
    <Text className="min-w-0 flex-1 text-label italic text-muted-foreground">{text}</Text>
  </View>
);
