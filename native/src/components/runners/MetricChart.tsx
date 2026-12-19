import { metricPath } from "@nexul/client-core/machineMetrics";
import { View } from "react-native";
import Svg, { Line, Path } from "react-native-svg";
import { useCSSVariable } from "uniwind";

import { Microheader } from "@/components/Microheader";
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

// One measure over a range: its share now in mono, then a neutral line on a hairline floor, as on the web.
export const MetricChart = ({ label, values, percent, detail, limit, span = "24h", spanWords = "24 hours", markers = [] }: MetricChartProps) => {
  const [border, muted, foreground] = useCSSVariable(["--color-border", "--color-muted-foreground", "--color-foreground"]);
  const width = Math.max(values.length, 1);
  return (
    <View
      accessible
      accessibilityLabel={`${label} used over the last ${spanWords}, ${Math.round(percent)}% now, ${detail}${markers.length > 0 ? `, ${markers.length} ${markers.length === 1 ? "deploy" : "deploys"} marked` : ""}`}
      className="gap-2 rounded-xl border border-border bg-card p-4"
    >
      <Microheader>{label}</Microheader>
      <View className="flex-row flex-wrap items-baseline gap-x-2">
        <Text className="font-mono text-xl">{`${Math.round(percent)}%`}</Text>
        <Text className="font-mono text-xs text-muted-foreground">{detail}</Text>
      </View>
      <Svg width="100%" height={48} viewBox={`0 0 ${width} 100`} preserveAspectRatio="none">
        <Line x1={0} y1={100} x2={width} y2={100} stroke={String(border)} strokeWidth={1} vectorEffect="non-scaling-stroke" />
        {limit !== undefined && (
          <Line x1={0} y1={100 - limit} x2={width} y2={100 - limit} stroke={String(muted)} strokeOpacity={0.5} strokeWidth={1} strokeDasharray="3 3" vectorEffect="non-scaling-stroke" />
        )}
        {markers.map((m) => (
          <Line key={m.id} x1={m.at} y1={0} x2={m.at} y2={100} stroke={String(muted)} strokeOpacity={0.6} strokeWidth={1} strokeDasharray="2 2" vectorEffect="non-scaling-stroke" />
        ))}
        <Path d={metricPath(values)} fill="none" stroke={String(foreground)} strokeOpacity={0.7} strokeWidth={1.5} strokeLinejoin="round" vectorEffect="non-scaling-stroke" />
      </Svg>
      <View className="flex-row justify-between">
        <Text className="font-mono text-micro text-muted-foreground">{`${span} ago`}</Text>
        <Text className="font-mono text-micro text-muted-foreground">now</Text>
      </View>
    </View>
  );
};
