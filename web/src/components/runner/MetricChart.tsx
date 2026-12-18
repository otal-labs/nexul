import { metricPath } from "@nexul/client-core/machineMetrics";

interface ChartMarker {
  id: string;
  // Where it falls, in slots from the chart's start.
  at: number;
  label: string;
}

interface MetricChartProps {
  label: string;
  values: (number | null)[];
  percent: number;
  detail: string;
  // A dashed hairline at the rule's limit, in percent.
  limit?: number;
  // How far back the chart reaches, on its axis and in words: "24h" and "24 hours" unless said.
  span?: string;
  spanWords?: string;
  // A muted tick at each deploy, so a change lines up with its effect.
  markers?: ChartMarker[];
}

// One measure over a range: its latest share in mono, then a neutral line on a hairline floor; colour is left to the
// status line under the charts.
export const MetricChart = ({ label, values, percent, detail, limit, span = "24h", spanWords = "24 hours", markers = [] }: MetricChartProps) => (
  <figure className="min-w-0">
    <figcaption className="flex min-w-0 items-baseline gap-2 text-xs">
      <span className="text-muted-foreground">{label}</span>
      <span className="font-mono text-row tabular-nums">{`${Math.round(percent)}%`}</span>
      <span className="truncate font-mono text-muted-foreground tabular-nums">{detail}</span>
    </figcaption>
    <svg
      role="img"
      aria-label={`${label} used over the last ${spanWords}, ${Math.round(percent)}% now`}
      viewBox={`0 0 ${values.length} 100`}
      preserveAspectRatio="none"
      className="mt-2 h-10 w-full overflow-visible"
    >
      <line x1={0} y1={100} x2={values.length} y2={100} className="stroke-border" vectorEffect="non-scaling-stroke" />
      {limit !== undefined && (
        <line x1={0} y1={100 - limit} x2={values.length} y2={100 - limit} className="stroke-muted-foreground/50" strokeDasharray="3 3" vectorEffect="non-scaling-stroke" />
      )}
      {markers.map((m) => (
        <line key={m.id} x1={m.at} y1={0} x2={m.at} y2={100} className="stroke-muted-foreground/60" strokeDasharray="2 2" vectorEffect="non-scaling-stroke">
          <title>{`Deploy ${m.label}`}</title>
        </line>
      ))}
      <path d={metricPath(values)} fill="none" className="stroke-foreground/70" strokeWidth={1.5} strokeLinejoin="round" vectorEffect="non-scaling-stroke" />
    </svg>
    <div className="mt-1 flex justify-between font-mono text-micro text-muted-foreground">
      <span>{`${span} ago`}</span>
      <span>now</span>
    </div>
  </figure>
);
