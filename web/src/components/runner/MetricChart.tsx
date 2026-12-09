import { metricPath } from "@/utils/MachineMetricsUtility";

interface MetricChartProps {
  label: string;
  values: (number | null)[];
  percent: number;
  detail: string;
  // A dashed hairline at the rule's limit, in percent.
  limit?: number;
}

// One measure over the last day: its latest share in mono, then a neutral line on a hairline floor; colour is left to
// the status line under the charts.
export const MetricChart = ({ label, values, percent, detail, limit }: MetricChartProps) => (
  <figure className="min-w-0">
    <figcaption className="flex min-w-0 items-baseline gap-2 text-xs">
      <span className="text-muted-foreground">{label}</span>
      <span className="font-mono text-row tabular-nums">{`${Math.round(percent)}%`}</span>
      <span className="truncate font-mono text-muted-foreground tabular-nums">{detail}</span>
    </figcaption>
    <svg
      role="img"
      aria-label={`${label} used over the last 24 hours, ${Math.round(percent)}% now`}
      viewBox={`0 0 ${values.length} 100`}
      preserveAspectRatio="none"
      className="mt-2 h-10 w-full overflow-visible"
    >
      <line x1={0} y1={100} x2={values.length} y2={100} className="stroke-border" vectorEffect="non-scaling-stroke" />
      {limit !== undefined && (
        <line x1={0} y1={100 - limit} x2={values.length} y2={100 - limit} className="stroke-muted-foreground/50" strokeDasharray="3 3" vectorEffect="non-scaling-stroke" />
      )}
      <path d={metricPath(values)} fill="none" className="stroke-foreground/70" strokeWidth={1.5} strokeLinejoin="round" vectorEffect="non-scaling-stroke" />
    </svg>
    <div className="mt-1 flex justify-between font-mono text-micro text-muted-foreground">
      <span>24h ago</span>
      <span>now</span>
    </div>
  </figure>
);
