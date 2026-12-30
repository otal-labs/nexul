import { View } from "react-native";

import { Sparkline } from "@/components/runners/Sparkline";
import { Text } from "@/components/ui/text";

interface MetricChartProps {
  label: string;
  values: (number | null)[];
  percent: number;
  detail: string;
  // A dashed hairline at the rule's limit, in percent.
  limit?: number;
  span?: string;
  spanWords?: string;
  // Dashed verticals at each deploy, in slots from the range's start.
  markers?: { id: string; at: number }[];
}

// One measure over a range: its share now, large, then the line it took to get there. It sits in a well.
export const MetricChart = ({ label, values, percent, detail, limit, span = "24h", spanWords = "24 hours", markers = [] }: MetricChartProps) => (
  <View
    accessible
    accessibilityLabel={`${label} used over the last ${spanWords}, ${Math.round(percent)}% now, ${detail}${markers.length > 0 ? `, ${markers.length} ${markers.length === 1 ? "deploy" : "deploys"} marked` : ""}`}
    className="px-4 py-3"
  >
    <Text className="text-label font-medium text-muted-foreground">{label}</Text>
    <View className="flex-row flex-wrap items-baseline gap-x-2">
      <Text className="text-screen-title font-semibold tabular-nums tracking-[-0.6px]">{`${Math.round(percent)}%`}</Text>
      <Text className="text-row tabular-nums text-muted-foreground">{detail}</Text>
    </View>
    <View className="pt-2">
      <Sparkline values={values} height={64} limit={limit} markers={markers} />
    </View>
    <View className="flex-row justify-between pt-1">
      <Text className="text-micro text-muted-foreground">{`${span} ago`}</Text>
      <Text className="text-micro text-muted-foreground">now</Text>
    </View>
  </View>
);
