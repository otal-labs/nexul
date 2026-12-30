import { memo } from "react";
import { View } from "react-native";

import { formatLogTimestamp } from "@nexul/client-core/deployLog";

import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

interface LogLineProps {
  // Unix milliseconds.
  ts: number;
  text: string;
  // Written to stderr, which is the only colour here: a bar at the edge, never a tint on the text.
  error?: boolean;
}

// One line is one view and one text, its time inside it, so a long line wraps under it and keeps the phone's whole width.
const LogLineView = ({ ts, text, error = false }: LogLineProps) => (
  <View className={cn("border-l-2 px-3.5 py-0.5", error ? "border-destructive" : "border-transparent")}>
    <Text className="font-mono text-row">
      <Text className="font-mono text-micro text-muted-foreground">{`${formatLogTimestamp(ts)}  `}</Text>
      <Text className="font-mono text-row">{text}</Text>
    </Text>
  </View>
);

export const LogLine = memo(LogLineView);
