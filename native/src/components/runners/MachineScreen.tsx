import { formatGigabytes } from "@nexul/client-core/machineMetrics";
import { Stack, useLocalSearchParams } from "expo-router";
import { ScrollView, View } from "react-native";

import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { MetricChart } from "@/components/runners/MetricChart";
import { ScreenHeader } from "@/components/ScreenHeader";
import { Text } from "@/components/ui/text";
import { useFetchMachineMetrics, useMachineName } from "@/hooks/MachineHooks";
import { formatMessageTime } from "@/lib/time";
import type { MachineMetrics } from "@/models/MachineMetrics";

// The disk rule as one line: the open episode in the warning hue, else what the rule watches, else that it is off.
// Turning it on or off stays on the web.
const DiskRule = ({ metrics }: { metrics: MachineMetrics }) => {
  const { disk_alert_since: since, disk_limit_percent: limit, disk_window_minutes: minutes } = metrics;
  return (
    <View className="flex-row items-center gap-2 px-1">
      {since && <View className="size-2.5 rounded-full bg-warning-mark" />}
      {since && <Text className="min-w-0 flex-1 text-body font-medium">{`Over ${limit}% since ${formatMessageTime(since)}`}</Text>}
      {!since && metrics.disk_alert && (
        <Text className="min-w-0 flex-1 text-row text-muted-foreground">{`Alerts when disk stays over ${limit}% for ${minutes} minutes`}</Text>
      )}
      {!since && !metrics.disk_alert && <Text className="min-w-0 flex-1 text-row text-muted-foreground">Disk alert off</Text>}
    </View>
  );
};

// A machine's disk and memory over the last day, where its disk notices open; the web's Runners page holds the rest.
export const MachineScreen = () => {
  const { id } = useLocalSearchParams<{ id: string }>();
  const name = useMachineName(id);
  const { data, error, isPending } = useFetchMachineMetrics(id);
  const latest = data?.latest;
  return (
    <ScrollView className="flex-1 bg-background" contentContainerClassName="pb-8">
      <Stack.Screen options={{ title: "Machine" }} />
      {isPending && <LoadingDisplay message="Loading the machine" />}
      {error && <ErrorDisplay error={error} notFound="This machine doesn't exist or you can't see it." />}
      {data && (
        <ScreenHeader eyebrow="Machine" title={name ?? "Machine"} meta="Disk and memory over the last 24 hours" className="pt-2" />
      )}
      {data && (
        <View className="gap-4 px-4">
          <DiskRule metrics={data} />
          {!latest && <EmptyRow message="No disk or memory samples from this machine in the last 24 hours." />}
          {latest && (
            <MetricChart
              label="Disk"
              values={data.disk_used_percent}
              percent={(latest.disk_used * 100) / latest.disk_total}
              detail={`${formatGigabytes(latest.disk_used)} of ${formatGigabytes(latest.disk_total)}`}
              limit={data.disk_limit_percent}
            />
          )}
          {latest && latest.memory_total > 0 && (
            <MetricChart
              label="Memory"
              values={data.memory_used_percent}
              percent={(latest.memory_used * 100) / latest.memory_total}
              detail={`${formatGigabytes(latest.memory_used)} of ${formatGigabytes(latest.memory_total)}`}
            />
          )}
        </View>
      )}
    </ScrollView>
  );
};
