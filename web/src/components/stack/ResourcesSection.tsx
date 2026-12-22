import { useState } from "react";

import { ALL_SERVICES } from "@nexul/client-core/stackStats";

import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsHint } from "@/components/settings/SettingsHint";
import { ResourceCharts } from "@/components/stack/ResourceCharts";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { useFetchStackStats } from "@/hooks/StackHooks";
import type { Stack } from "@/models/Stack";

const HOUR = { hours: 1, label: "1h", words: "hour" };
const RANGES = [
  HOUR,
  { hours: 24, label: "24h", words: "24 hours" },
  { hours: 168, label: "7d", words: "7 days" },
];

interface ResourcesSectionProps {
  stack: Stack;
}

// The stack's services' CPU and memory over the last hour, day or week, sampled by its machine's runner once a minute.
export const ResourcesSection = ({ stack }: ResourcesSectionProps) => {
  const [hours, setHours] = useState(1);
  const [service, setService] = useState(ALL_SERVICES);
  const { data, error, isPending } = useFetchStackStats(stack.id, hours);
  const range = RANGES.find((r) => r.hours === hours) ?? HOUR;
  return (
    <SettingsCard
      id="resources"
      title="Resources"
      aside={
        <ToggleGroup type="single" variant="segmented" size="xs" value={String(hours)} onValueChange={(next) => next && setHours(Number(next))} aria-label="Range">
          {RANGES.map((r) => (
            <ToggleGroupItem key={r.hours} value={String(r.hours)}>
              {r.label}
            </ToggleGroupItem>
          ))}
        </ToggleGroup>
      }
    >
      {isPending && <LoadingDisplay className="p-3" />}
      {error && <ErrorDisplay error={error} title="Couldn't load CPU and memory." />}
      {data && data.services.length === 0 && <EmptyRow flush>{`No CPU or memory samples from this stack's containers in the last ${range.words}. Containers on a Windows host are not charted yet.`}</EmptyRow>}
      {data && data.services.length > 0 && <ResourceCharts stats={data} service={service} onService={setService} span={range.label} spanWords={range.words} />}
      {data?.deploys_hidden && data.services.length > 0 && <SettingsHint>You can't read this stack's deploys, so none is marked.</SettingsHint>}
    </SettingsCard>
  );
};
