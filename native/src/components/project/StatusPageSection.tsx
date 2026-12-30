import { View } from "react-native";

import type { StatusIncident, StatusPage } from "@nexul/client-core/statusPage";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { FactRow } from "@/components/FactRow";
import { AddressRow } from "@/components/project/AddressRow";
import { Skeleton } from "@/components/Skeleton";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { useFetchStatusPage } from "@/hooks/StatusPageHooks";
import { cn } from "@/lib/utils";
import { formatSendTime } from "@/lib/time";
import { incidentDot } from "@/models/StatusPage";

// Read-only: only the web has the form to change the page, so the phone points there.
export const StatusPageSection = ({ projectId }: { projectId: string }) => {
  const { data, error, isPending } = useFetchStatusPage(projectId);
  return (
    <View className="gap-3.5">
      <View className="gap-2">
        <Well title="Status page">
          {isPending && <Skeleton message="Loading the status page" rows={2} className="px-4" />}
          {error && !data && <ErrorDisplay error={error} className="px-4 pb-3" />}
          {data && <PageFacts page={data.page} />}
        </Well>
        <Text className="px-4 text-row text-muted-foreground">Change the page in the web app, under Project settings.</Text>
      </View>
      {data?.page && (
        <Well title="Incidents">
          {data.incidents.length === 0 && <Text className="px-4 pb-3 text-label text-muted-foreground">No incidents in the last 30 days.</Text>}
          {data.incidents.map((incident) => (
            <IncidentRow key={incident.id} incident={incident} />
          ))}
        </Well>
      )}
    </View>
  );
};

const PageFacts = ({ page }: { page: StatusPage | null }) => (
  <>
    <FactRow label="Public">
      <View className={cn("size-2 rounded-full", page?.public ? "bg-success" : "bg-muted-foreground")} />
      <Text className="text-label">{page?.public ? "Public" : "Off"}</Text>
    </FactRow>
    {page?.url && <AddressRow url={page.url} />}
    {page && (
      <FactRow label="Title">
        <Text className="shrink text-right text-label">{page.title}</Text>
      </FactRow>
    )}
    {page && page.stacks.length > 0 && (
      <FactRow label="Services">
        <Text className="shrink text-right text-label">{page.stacks.map((s) => s.name).join(", ")}</Text>
      </FactRow>
    )}
  </>
);

// The incident's name, whether it is still on, when, and the line strangers read; a default line stays muted.
const IncidentRow = ({ incident }: { incident: StatusIncident }) => (
  <View className="gap-0.5 px-4 pb-3 pt-1.5">
    <View className="flex-row items-center gap-2">
      <Text numberOfLines={2} className="min-w-0 shrink text-body font-medium">
        {incident.name}
      </Text>
      <View className={cn("size-2 rounded-full", incidentDot(incident))} />
      <Text className="text-row text-muted-foreground">{incident.ended_at ? "Resolved" : "Ongoing"}</Text>
    </View>
    <Text className="text-row tabular-nums text-muted-foreground">
      {formatSendTime(incident.started_at)}
      {incident.ended_at && ` – ${formatSendTime(incident.ended_at)}`}
    </Text>
    <Text className={cn("text-row", !incident.written && "text-muted-foreground")}>{incident.summary}</Text>
  </View>
);
