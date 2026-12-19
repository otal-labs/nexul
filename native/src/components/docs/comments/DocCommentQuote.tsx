import { View } from "react-native";

import { Text } from "@/components/ui/text";

// The doc text a comment is about, as the web's margin quotes it.
export const DocCommentQuote = ({ text, lines = 3 }: { text: string; lines?: number }) => (
  <View className="border-l-2 border-input pl-2.5">
    <Text numberOfLines={lines} className="text-xs leading-4 text-muted-foreground">
      {text}
    </Text>
  </View>
);
