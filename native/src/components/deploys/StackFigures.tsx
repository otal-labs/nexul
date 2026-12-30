import type { ReactNode } from "react";
import { View } from "react-native";

import { ALL_SERVICES, cpuPercent, formatMemory, latestOf, peakOf, pickSeries, scaled, type StackStats } from "@nexul/client-core/stackStats";

import { Sparkline } from "@/components/runners/Sparkline";
import { Text } from "@/components/ui/text";
import { useFetchStackStats } from "@/hooks/StackHooks";

interface FigureProps {
  label: string;
  // Left out while it loads, so the well holds its place with its name on.
  value?: string;
  unit?: string;
  children?: ReactNode;
}

const Figure = ({ label, value = "", unit = "", children }: FigureProps) => (
  <View accessible aria-label={value ? `${label} ${value}${unit}, over the last hour` : `Loading ${label}`} className="h-[118px] flex-1 rounded-xl bg-card px-4 py-3">
    <Text numberOfLines={1} maxFontSizeMultiplier={1.3} className="text-row font-medium text-muted-foreground">
      {label}
    </Text>
    <Text numberOfLines={1} adjustsFontSizeToFit maxFontSizeMultiplier={1.3} className="text-screen-title font-semibold tabular-nums tracking-[-0.6px]">
      {value}
      <Text className="text-label font-medium tracking-normal text-muted-foreground">{unit}</Text>
    </Text>
    <View className="flex-1 justify-end">{children}</View>
  </View>
);

const Figures = ({ stats }: { stats: StackStats }) => {
  const series = pickSeries(stats, ALL_SERVICES);
  const cpu = series.cpu.map((v) => (v === null ? null : cpuPercent(v)));
  const [memory = "", unit = ""] = formatMemory(latestOf(series.memory) ?? 0).split(" ");
  return (
    <>
      <Figure label="CPU" value={String(Math.round(latestOf(cpu) ?? 0))} unit="%">
        <Sparkline values={scaled(cpu, Math.max(100, peakOf(cpu)))} height={32} />
      </Figure>
      <Figure label="Memory" value={memory} unit={` ${unit}`}>
        <Sparkline values={scaled(series.memory, series.memoryLimit)} height={32} />
      </Figure>
    </>
  );
};

// What the stack uses now, over the last hour; the wells hold their place while they load and go when nothing was sampled.
export const StackFigures = ({ stackId }: { stackId: string }) => {
  const { data, isPending } = useFetchStackStats(stackId, 1);
  if (!isPending && !data?.services.length) return null;
  return (
    <View className="flex-row gap-2.5">
      {isPending && <Figure label="CPU" />}
      {isPending && <Figure label="Memory" />}
      {data && <Figures stats={data} />}
    </View>
  );
};
