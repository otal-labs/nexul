import { metricPath } from "@nexul/client-core/machineMetrics";
import Svg, { Line, Path } from "react-native-svg";
import { useCSSVariable } from "uniwind";

interface SparklineProps {
  // Slots on a 0 to 100 scale, null where no sample reached one.
  values: (number | null)[];
  height: number;
  // A dashed line at a rule's limit, in percent.
  limit?: number | undefined;
  // Dashed verticals, in slots from the range's start.
  markers?: { id: string; at: number }[];
}

const DASH = { strokeOpacity: 0.5, strokeWidth: 1, strokeDasharray: "3 3", vectorEffect: "non-scaling-stroke" } as const;

// One ink line and nothing else: the figure beside it is what is read, this says where it came from.
export const Sparkline = ({ values, height, limit, markers = [] }: SparklineProps) => {
  const [muted, ink] = useCSSVariable(["--color-muted-foreground", "--color-soft-foreground"]);
  const width = Math.max(values.length, 1);
  return (
    <Svg width="100%" height={height} viewBox={`0 -2 ${width} 104`} preserveAspectRatio="none">
      {limit !== undefined && <Line x1={0} y1={100 - limit} x2={width} y2={100 - limit} stroke={String(muted)} {...DASH} />}
      {markers.map((m) => (
        <Line key={m.id} x1={m.at} y1={0} x2={m.at} y2={100} stroke={String(muted)} {...DASH} />
      ))}
      <Path d={metricPath(values)} fill="none" stroke={String(ink)} strokeWidth={1.75} strokeLinejoin="round" strokeLinecap="round" vectorEffect="non-scaling-stroke" />
    </Svg>
  );
};
