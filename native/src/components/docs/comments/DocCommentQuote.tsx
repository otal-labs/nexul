import { View } from "react-native";

import { textDirection } from "@nexul/client-core/textDirection";

import { Text } from "@/components/ui/text";
import { rtlRow, rtlText } from "@/lib/rtl";

// The doc text a comment is about, as the web's margin quotes it.
export const DocCommentQuote = ({ text, lines = 3 }: { text: string; lines?: number }) => {
  const rtl = textDirection(text) === "rtl";
  return (
    <View className="border-s-2 border-input ps-2.5" style={rtl && rtlRow}>
      <Text numberOfLines={lines} className="text-xs leading-4 text-muted-foreground" style={rtl && rtlText}>
        {text}
      </Text>
    </View>
  );
};
