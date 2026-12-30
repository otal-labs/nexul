import { formatGigabytes, type MachineMetrics } from "@nexul/client-core/machineMetrics";
import { useLocalSearchParams } from "expo-router";
import { View } from "react-native";

import { isNotFound } from "@/api/errors";
import { Dot } from "@/components/Dot";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { MetricChart } from "@/components/runners/MetricChart";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenFill, ScreenScroll } from "@/components/screen/Screen";
import { RecordSkeleton } from "@/components/Skeleton";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { useFetchMachineMetrics, useMachineName } from "@/hooks/MachineHooks";
import { formatMessageTime } from "@/lib/time";

// The disk rule as one line: the open episode as a warning, else what the rule watches, else that it is off.
// Turning it on or off stays on the web.
const DiskRule = ({ metrics }: { metrics: MachineMetrics }) => {
  const { disk_alert_since: since, disk_limit_percent: limit, disk_window_minutes: minutes } = metrics;
  return (
    <>
      {since && (
        <View className="flex-row items-center gap-3 rounded-xl bg-card px-4 py-3">
          <Dot className="bg-warning-mark" />
          <Text className="min-w-0 flex-1 text-body font-medium">{`Over ${limit}% since ${formatMessageTime(since)}`}</Text>
        </View>
      )}
      {!since && (
        <Text className="px-1 text-label text-muted-foreground">{metrics.disk_alert ? `Alerts when disk stays over ${limit}% for ${minutes} minutes` : "Disk alert off"}</Text>
      )}
    </>
  );
};

// A machine's disk and memory over the last day, where its disk notices open; the web's Runners page holds the rest.
export const MachineScreen = () => {
  const { id } = useLocalSearchParams<{ id: string }>();
  const name = useMachineName(id);
  const { data, error, isPending } = useFetchMachineMetrics(id);
  // A refusal means the machine is gone or no longer the viewer's, so what was read before goes too.
  const metrics = isNotFound(error) ? undefined : data;
  const latest = metrics?.latest;
  return (
    <Screen title={name ?? "Machine"}>
      {!metrics && (
        <ScreenFill>
          {isPending && <RecordSkeleton message="Loading the machine" />}
          {error && <ErrorDisplay error={error} notFound="This machine doesn't exist or you can't see it." />}
        </ScreenFill>
      )}
      {metrics && (
        <ScreenScroll>
          {error && <ErrorDisplay error={error} />}
          <RecordTitle eyebrow={name && "Machine"} title={name ?? "Machine"} meta="Disk and memory over the last 24 hours" />
          <View className="gap-3.5 px-4">
            <DiskRule metrics={metrics} />
            {!latest && <Text className="px-1 text-label text-muted-foreground">No disk or memory samples from this machine in the last 24 hours.</Text>}
            {latest && (
              <Well>
                <MetricChart
                  label="Disk"
                  values={metrics.disk_used_percent}
                  percent={(latest.disk_used * 100) / latest.disk_total}
                  detail={`${formatGigabytes(latest.disk_used)} of ${formatGigabytes(latest.disk_total)}`}
                  limit={metrics.disk_limit_percent}
                />
              </Well>
            )}
            {latest && latest.memory_total > 0 && (
              <Well>
                <MetricChart
                  label="Memory"
                  values={metrics.memory_used_percent}
                  percent={(latest.memory_used * 100) / latest.memory_total}
                  detail={`${formatGigabytes(latest.memory_used)} of ${formatGigabytes(latest.memory_total)}`}
                />
              </Well>
            )}
          </View>
        </ScreenScroll>
      )}
    </Screen>
  );
};
