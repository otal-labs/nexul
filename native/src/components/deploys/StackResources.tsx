import { useState } from "react";
import { View } from "react-native";

import { ALL_SERVICES, cpuPercent, deploySlots, formatMemory, latestOf, peakOf, pickSeries, scaled, type StackStats } from "@nexul/client-core/stackStats";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { MetricChart } from "@/components/runners/MetricChart";
import { Segments } from "@/components/Segments";
import { Text } from "@/components/ui/text";
import { useFetchStackStats } from "@/hooks/StackHooks";

const HOUR = { hours: 1, label: "1h", words: "hour" };
const RANGES = [
  HOUR,
  { hours: 24, label: "24h", words: "24 hours" },
  { hours: 168, label: "7d", words: "7 days" },
];

const Charts = ({ stats, service, range }: { stats: StackStats; service: string; range: typeof HOUR }) => {
  const series = pickSeries(stats, service);
  const cpu = series.cpu.map((v) => (v === null ? null : cpuPercent(v)));
  const cpuPeak = peakOf(cpu);
  const memoryNow = latestOf(series.memory) ?? 0;
  const markers = deploySlots(stats);
  return (
    <>
      <MetricChart
        label="CPU"
        values={scaled(cpu, Math.max(100, cpuPeak))}
        percent={latestOf(cpu) ?? 0}
        detail={`peak ${Math.round(cpuPeak)}% of a core`}
        span={range.label}
        spanWords={range.words}
        markers={markers}
      />
      <MetricChart
        label="Memory"
        values={scaled(series.memory, series.memoryLimit)}
        percent={series.memoryLimit > 0 ? (memoryNow * 100) / series.memoryLimit : 0}
        detail={`${formatMemory(memoryNow)} of ${formatMemory(series.memoryLimit)}`}
        span={range.label}
        spanWords={range.words}
        markers={markers}
      />
    </>
  );
};

// The stack's CPU and memory over the last hour, day or week, every service summed or one picked, deploys marked.
export const StackResources = ({ stackId }: { stackId: string }) => {
  const [hours, setHours] = useState(1);
  const [service, setService] = useState(ALL_SERVICES);
  const { data, error, isPending } = useFetchStackStats(stackId, hours);
  const range = RANGES.find((r) => r.hours === hours) ?? HOUR;
  // A picked service that has no samples in the new range falls back to the whole stack.
  const picked = data?.services.some((s) => s.service === service) ? service : ALL_SERVICES;
  const choices = [ALL_SERVICES, ...(data?.services.map((s) => s.service) ?? [])];
  return (
    <View className="pb-1">
      <Segments
        label="Range"
        value={String(hours)}
        onChange={(next) => setHours(Number(next))}
        segments={RANGES.map((r) => ({ value: String(r.hours), label: r.label, name: `Last ${r.words}` }))}
      />
      {/* Two charts' height, so a new range changes the lines and not the page. */}
      {isPending && <View role="progressbar" aria-label="Loading CPU and memory" className="h-[330px]" />}
      {error && <ErrorDisplay error={error} className="px-4" />}
      {data && data.services.length === 0 && (
        <Text className="px-4 py-2 text-label text-muted-foreground">
          {`No CPU or memory samples from this stack's containers in the last ${range.words}. Containers on a Windows host are not charted yet.`}
        </Text>
      )}
      {data && data.services.length > 0 && (
        <>
          {data.services.length > 1 && (
            <Segments label="Service" value={picked} onChange={setService} segments={choices.map((choice) => ({ value: choice, label: choice || "All services" }))} />
          )}
          <Charts stats={data} service={picked} range={range} />
        </>
      )}
    </View>
  );
};
