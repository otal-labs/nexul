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
}

// One measure over the last day: its share now in mono, then a neutral line on a hairline floor, as on the web.
export const MetricChart = ({ label, values, percent, detail, limit }: MetricChartProps) => {
  const [border, muted, foreground] = useCSSVariable(["--color-border", "--color-muted-foreground", "--color-foreground"]);
  const width = Math.max(values.length, 1);
  return (
    <View
      accessible
      accessibilityLabel={`${label} used over the last 24 hours, ${Math.round(percent)}% now, ${detail}`}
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
        <Path d={metricPath(values)} fill="none" stroke={String(foreground)} strokeOpacity={0.7} strokeWidth={1.5} strokeLinejoin="round" vectorEffect="non-scaling-stroke" />
      </Svg>
      <View className="flex-row justify-between">
        <Text className="font-mono text-micro text-muted-foreground">24h ago</Text>
        <Text className="font-mono text-micro text-muted-foreground">now</Text>
      </View>
    </View>
  );
};
