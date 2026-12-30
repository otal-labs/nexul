import { RelativeTime } from "@/components/RelativeTime";
import { Text } from "@/components/ui/text";

// A row's age, at its right.
export const When = ({ iso }: { iso: string }) => (
  <Text className="shrink-0 text-row tabular-nums text-muted-foreground">
    <RelativeTime iso={iso} />
  </Text>
);
