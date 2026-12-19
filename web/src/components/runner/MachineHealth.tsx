import { useId } from "react";

import { machineAnswer } from "@nexul/client-core/actionState";
import { formatGigabytes } from "@nexul/client-core/machineMetrics";

import { ActionSwitch } from "@/components/action/ActionSwitch";
import { EmptyRow } from "@/components/EmptyRow";
import { MetricChart } from "@/components/runner/MetricChart";
import { useSetDiskAlert } from "@/hooks/MachineHooks";
import type { MachineMetrics } from "@/models/MachineMetrics";
import type { Machine } from "@/models/Runner";
import { formatClockTime } from "@/utils/TimeUtility";

interface MachineHealthProps {
  machine: Machine;
  metrics: MachineMetrics;
}

// Disk and memory side by side over the last day, then the disk rule as a switch row whose state reads beside it.
export const MachineHealth = ({ machine, metrics }: MachineHealthProps) => {
  const setDiskAlert = useSetDiskAlert(machine.id);
  const ruleId = useId();
  const { latest, disk_limit_percent: limit, disk_window_minutes: minutes } = metrics;
  return (
    <div className="space-y-3">
      {!latest && <EmptyRow flush>No disk or memory samples from this machine in the last 24 hours.</EmptyRow>}
      {latest && (
        <div className="grid grid-cols-1 gap-x-8 gap-y-4 @[36rem]:grid-cols-2">
          <MetricChart
            label="Disk"
            values={metrics.disk_used_percent}
            percent={(latest.disk_used * 100) / latest.disk_total}
            detail={`${formatGigabytes(latest.disk_used)} of ${formatGigabytes(latest.disk_total)}`}
            limit={limit}
          />
          {latest.memory_total > 0 && (
            <MetricChart
              label="Memory"
              values={metrics.memory_used_percent}
              percent={(latest.memory_used * 100) / latest.memory_total}
              detail={`${formatGigabytes(latest.memory_used)} of ${formatGigabytes(latest.memory_total)}`}
            />
          )}
        </div>
      )}
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs">
        <ActionSwitch
          permission="machines:write"
          answer={machineAnswer(machine, "machines:write")}
          verb="change this machine's alerts"
          size="sm"
          checked={metrics.disk_alert}
          disabled={setDiskAlert.isPending}
          onCheckedChange={(next) => setDiskAlert.mutate(next)}
          aria-label="Disk alert"
          labelledBy={ruleId}
        />
        <span id={ruleId} className="text-muted-foreground">{`Alert when disk stays over ${limit}% for ${minutes} minutes`}</span>
        {metrics.disk_alert_since && (
          <span className="flex items-baseline gap-1.5">
            <span aria-hidden className="size-2 shrink-0 self-center rounded-full bg-warning-mark" />
            {`Over ${limit}% since ${formatClockTime(metrics.disk_alert_since)}`}
          </span>
        )}
      </div>
    </div>
  );
};
