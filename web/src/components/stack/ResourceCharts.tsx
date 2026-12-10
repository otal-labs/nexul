import { MetricChart } from "@/components/runner/MetricChart";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import type { StackStats } from "@/models/StackStats";
import { ALL_SERVICES, cpuPercent, deploySlots, formatMemory, latestOf, peakOf, pickSeries, scaled } from "@/utils/StackStatsUtility";

// A segmented control holds five choices; past that the services fold into a select.
const MAX_SEGMENTS = 5;

interface ResourceChartsProps {
  stats: StackStats;
  service: string;
  onService: (service: string) => void;
  span: string;
  spanWords: string;
}

// The stack's CPU and memory side by side, for every service summed or one of them, with a tick at each deploy.
export const ResourceCharts = ({ stats, service, onService, span, spanWords }: ResourceChartsProps) => {
  const picked = stats.services.some((s) => s.service === service) ? service : ALL_SERVICES;
  const series = pickSeries(stats, picked);
  const cpu = series.cpu.map((v) => (v === null ? null : cpuPercent(v)));
  const cpuNow = latestOf(cpu) ?? 0;
  const cpuPeak = peakOf(cpu);
  const memoryNow = latestOf(series.memory) ?? 0;
  const markers = deploySlots(stats);
  const choices = [ALL_SERVICES, ...stats.services.map((s) => s.service)];
  const name = (choice: string) => choice || "All services";
  return (
    <div className="space-y-4">
      {choices.length <= MAX_SEGMENTS + 1 && (
        <ToggleGroup type="single" variant="segmented" size="xs" value={picked} onValueChange={(next) => onService(next)} aria-label="Service">
          {choices.map((choice) => (
            <ToggleGroupItem key={choice} value={choice} title={name(choice)}>
              <span className="max-w-40 truncate font-mono">{name(choice)}</span>
            </ToggleGroupItem>
          ))}
        </ToggleGroup>
      )}
      {choices.length > MAX_SEGMENTS + 1 && (
        <Select value={picked || "all"} onValueChange={(next) => onService(next === "all" ? ALL_SERVICES : next)}>
          <SelectTrigger aria-label="Service" className="h-8 w-auto max-w-56">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {choices.map((choice) => (
              <SelectItem key={choice} value={choice || "all"}>
                <span className="max-w-40 truncate font-mono">{name(choice)}</span>
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      )}
      <div className="grid grid-cols-1 gap-x-8 gap-y-4 @[36rem]:grid-cols-2">
        <MetricChart
          label="CPU"
          values={scaled(cpu, Math.max(100, cpuPeak))}
          percent={cpuNow}
          detail={`peak ${Math.round(cpuPeak)}% of a core`}
          span={span}
          spanWords={spanWords}
          markers={markers}
        />
        <MetricChart
          label="Memory"
          values={scaled(series.memory, series.memoryLimit)}
          percent={series.memoryLimit > 0 ? (memoryNow * 100) / series.memoryLimit : 0}
          detail={`${formatMemory(memoryNow)} of ${formatMemory(series.memoryLimit)}`}
          span={span}
          spanWords={spanWords}
          markers={markers}
        />
      </div>
    </div>
  );
};
