import { View } from "react-native";

import type { Reaction } from "@nexul/client-core/chat";

import { Text } from "@/components/ui/text";

// Reactions read here as emoji and count; adding one happens on the web, phones type emoji from their keyboard.
export const MessageReactions = ({ reactions }: { reactions: Reaction[] }) => (
  <View className="flex-row flex-wrap gap-1.5 pt-1">
    {reactions.map((r) => (
      <View key={r.emoji} accessible accessibilityLabel={`${r.emoji} ${r.user_ids.length}`} className="min-h-[30px] flex-row items-center gap-1.5 rounded-full bg-secondary px-3">
        <Text className="text-label">{r.emoji}</Text>
        <Text className="text-row font-medium tabular-nums">{r.user_ids.length}</Text>
      </View>
    ))}
  </View>
);
