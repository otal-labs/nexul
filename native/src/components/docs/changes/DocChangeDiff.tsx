import { docChangeRows, shownChangeText } from "@nexul/client-core/docChanges";
import { useMemo } from "react";
import { View } from "react-native";

import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

const lineTone = { context: "", add: "bg-success/10", remove: "bg-destructive/10" } as const;
const signTone = { context: "text-muted-foreground", add: "text-success", remove: "text-destructive" } as const;
const sign = { context: " ", add: "+", remove: "-" } as const;

// The proposal is a stranger's or an agent's text until accepted, so it shows as plain lines against the live text, never rendered.
export const DocChangeDiff = ({ current, after }: { current: string; after: string }) => {
  const rows = useMemo(() => docChangeRows(current, after), [current, after]);
  return (
    <View className="overflow-hidden rounded-md border border-border bg-muted/40 py-1">
      {rows.map((row, i) =>
        row.type === "fold" ? (
          <Text key={i} className="px-3 py-1 font-mono text-micro text-muted-foreground">
            {row.count === 1 ? "1 unchanged line" : `${row.count} unchanged lines`}
          </Text>
        ) : (
          <View key={i} className={cn("flex-row gap-2 px-3", lineTone[row.type])}>
            <Text aria-hidden className={cn("font-mono text-xs leading-5", signTone[row.type])}>
              {sign[row.type]}
            </Text>
            <Text
              aria-label={row.type === "context" ? undefined : `${row.type === "add" ? "Added" : "Removed"}: ${shownChangeText(row.text)}`}
              className={cn("flex-1 font-mono text-xs leading-5", row.text === "" && "text-muted-foreground")}
            >
              {row.type === "context" ? row.text : shownChangeText(row.text)}
            </Text>
          </View>
        ),
      )}
    </View>
  );
};
