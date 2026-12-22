import { Siren } from "lucide-react";
import type { FormEvent } from "react";

import type { StatusIncident } from "@nexul/client-core/statusPage";

import { ActionButton } from "@/components/action/ActionButton";
import { EmptyRow } from "@/components/EmptyRow";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { Input } from "@/components/ui/input";
import { useSaveIncidentSummary } from "@/hooks/StatusPageHooks";
import { useActionState } from "@/hooks/useActionState";
import { useDraftText } from "@/hooks/useDraftText";
import { MAX_INCIDENT_SUMMARY, stateTone } from "@/models/StatusPage";
import { formatFullTime } from "@/utils/TimeUtility";

interface StatusIncidentListProps {
  projectId: string;
  incidents: StatusIncident[];
}

// The incidents the page shows now, each with the line strangers read; clearing a line puts the default back.
export const StatusIncidentList = ({ projectId, incidents }: StatusIncidentListProps) => (
  <SettingsCard id="status-incidents" title="Incidents" description="What the page shows, open first. Write the line strangers read; it shows at once." icon={Siren}>
    {incidents.length === 0 && <EmptyRow>No incidents in the last 30 days.</EmptyRow>}
    {incidents.length > 0 && (
      <ul className="divide-y divide-border">
        {incidents.map((incident) => (
          <IncidentRow key={incident.id} projectId={projectId} incident={incident} />
        ))}
      </ul>
    )}
  </SettingsCard>
);

const IncidentRow = ({ projectId, incident }: { projectId: string; incident: StatusIncident }) => {
  const save = useSaveIncidentSummary(projectId);
  const live = useActionState({ permission: "stacks:publish", projectId }).state === "live";
  const { text: summary, setText: setSummary, settle } = useDraftText(incident.written ? incident.summary : "");
  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    save.mutate({ id: incident.id, summary }, { onSuccess: () => settle(summary) });
  };
  return (
    <li className="space-y-2 py-3">
      <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 text-sm">
        <span className="min-w-0 truncate font-medium">{incident.name}</span>
        <SettingsStatus tone={incident.ended_at ? "muted" : stateTone[incident.state]}>{incident.ended_at ? "Resolved" : "Ongoing"}</SettingsStatus>
        <span className="font-mono text-xs text-muted-foreground tabular-nums">
          {formatFullTime(incident.started_at)}
          {incident.ended_at && ` – ${formatFullTime(incident.ended_at)}`}
        </span>
      </div>
      <form onSubmit={onSubmit} className="flex flex-col gap-2 @[27rem]:flex-row">
        <Input
          aria-label={`Summary of the ${incident.name} incident`}
          value={summary}
          onChange={(e) => setSummary(e.target.value)}
          placeholder={incident.written ? "Default summary" : incident.summary}
          maxLength={MAX_INCIDENT_SUMMARY}
          disabled={!live}
          className="flex-1"
        />
        <ActionButton permission="stacks:publish" projectId={projectId} verb="write an incident's summary" type="submit" size="sm" variant="outline" loading={save.isPending}>
          Save
        </ActionButton>
      </form>
    </li>
  );
};
