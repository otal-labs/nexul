import type { StatusState, StatusIncident } from "@nexul/client-core/statusPage";

const STATE_DOT: Record<StatusState, string> = { operational: "bg-success", degraded: "bg-warning-mark", down: "bg-destructive" };

// A resolved incident is history, so its dot goes quiet; an ongoing one keeps its state's hue.
export const incidentDot = (incident: StatusIncident): string => (incident.ended_at ? "bg-muted-foreground" : STATE_DOT[incident.state]);
