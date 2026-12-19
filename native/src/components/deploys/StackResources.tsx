import { useState } from "react";
import { ScrollView, View } from "react-native";

import { ALL_SERVICES, cpuPercent, deploySlots, formatMemory, latestOf, peakOf, pickSeries, scaled, type StackStats } from "@nexul/client-core/stackStats";

import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Microheader } from "@/components/Microheader";
import { MetricChart } from "@/components/runners/MetricChart";
import { Text } from "@/components/ui/text";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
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
    <View className="gap-3">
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
    </View>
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
    <View className="gap-2">
      <View className="flex-row items-center justify-between px-1">
        <Microheader>Resources</Microheader>
        <ToggleGroup type="single" variant="outline" value={String(hours)} onValueChange={(next) => next && setHours(Number(next))} aria-label="Range">
          {RANGES.map((r, i) => (
            <ToggleGroupItem key={r.hours} value={String(r.hours)} isFirst={i === 0} isLast={i === RANGES.length - 1} className="min-h-11 min-w-12" aria-label={`Last ${r.words}`}>
              <Text className="font-mono">{r.label}</Text>
            </ToggleGroupItem>
          ))}
        </ToggleGroup>
      </View>
      {isPending && <LoadingDisplay message="Loading CPU and memory" />}
      {error && <ErrorDisplay error={error} className="px-0" />}
      {data && data.services.length === 0 && (
        <EmptyRow message={`No CPU or memory samples from this stack's containers in the last ${range.words}. Containers on a Windows host are not charted yet.`} />
      )}
      {data && data.services.length > 0 && (
        <>
          {data.services.length > 1 && (
            <ScrollView horizontal showsHorizontalScrollIndicator={false}>
              <ToggleGroup type="single" variant="outline" value={picked || "all"} onValueChange={(next) => next && setService(next === "all" ? ALL_SERVICES : next)} aria-label="Service">
                {choices.map((choice, i) => (
                  <ToggleGroupItem key={choice} value={choice || "all"} isFirst={i === 0} isLast={i === choices.length - 1} className="min-h-11" aria-label={choice || "All services"}>
                    <Text className="font-mono" numberOfLines={1}>
                      {choice || "All services"}
                    </Text>
                  </ToggleGroupItem>
                ))}
              </ToggleGroup>
            </ScrollView>
          )}
          <Charts stats={data} service={picked} range={range} />
        </>
      )}
    </View>
  );
};
