import { View } from "react-native";

import type { StatusIncident, StatusPage } from "@nexul/client-core/statusPage";

import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { FactRow } from "@/components/FactRow";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Microheader } from "@/components/Microheader";
import { AddressRow } from "@/components/project/AddressRow";
import { Text } from "@/components/ui/text";
import { useFetchStatusPage } from "@/hooks/StatusPageHooks";
import { cn } from "@/lib/utils";
import { formatSendTime } from "@/lib/time";
import { incidentDot } from "@/models/StatusPage";

// Read-only: only the web has the form to change the page, so the phone points there.
export const StatusPageSection = ({ projectId }: { projectId: string }) => {
  const { data, error, isPending } = useFetchStatusPage(projectId);
  return (
    <View className="gap-6">
      <View className="gap-2">
        <Microheader className="px-1">Status page</Microheader>
        {isPending && <LoadingDisplay message="Loading the status page" />}
        {error && <ErrorDisplay error={error} className="px-0" />}
        {data && <PageCard page={data.page} />}
        <Text className="px-1 text-row text-muted-foreground">Change the page in the web app, under Project settings.</Text>
      </View>
      {data?.page && (
        <View className="gap-2">
          <Microheader className="px-1">Incidents</Microheader>
          {data.incidents.length === 0 && <EmptyRow message="No incidents in the last 30 days." />}
          {data.incidents.length > 0 && (
            <View className="overflow-hidden rounded-xl border border-border bg-card">
              {data.incidents.map((incident, i) => (
                <IncidentRow key={incident.id} incident={incident} first={i === 0} />
              ))}
            </View>
          )}
        </View>
      )}
    </View>
  );
};

const PageCard = ({ page }: { page: StatusPage | null }) => (
  <View className="overflow-hidden rounded-xl border border-border bg-card">
    <FactRow first label="Public">
      <View className={cn("size-2 rounded-full", page?.public ? "bg-success" : "bg-muted-foreground")} />
      <Text className="text-row">{page?.public ? "Public" : "Off"}</Text>
    </FactRow>
    {page?.url && <AddressRow url={page.url} />}
    {page && (
      <FactRow label="Title">
        <Text className="shrink text-right text-row">{page.title}</Text>
      </FactRow>
    )}
    {page && page.stacks.length > 0 && (
      <FactRow label="Services">
        <Text className="shrink text-right text-row">{page.stacks.map((s) => s.name).join(", ")}</Text>
      </FactRow>
    )}
  </View>
);

// The incident's name, whether it is still on, when, and the line strangers read; a default line stays muted.
const IncidentRow = ({ incident, first }: { incident: StatusIncident; first: boolean }) => (
  <View className={cn("gap-1 px-4 py-3", !first && "border-t border-border")}>
    <View className="flex-row items-center gap-2">
      <Text numberOfLines={2} className="min-w-0 shrink text-body font-medium">
        {incident.name}
      </Text>
      <View className={cn("size-2 rounded-full", incidentDot(incident))} />
      <Text className="text-row text-muted-foreground">{incident.ended_at ? "Resolved" : "Ongoing"}</Text>
    </View>
    <Text className="font-mono text-xs text-muted-foreground">
      {formatSendTime(incident.started_at)}
      {incident.ended_at && ` – ${formatSendTime(incident.ended_at)}`}
    </Text>
    <Text className={cn("text-row", !incident.written && "text-muted-foreground")}>{incident.summary}</Text>
  </View>
);
