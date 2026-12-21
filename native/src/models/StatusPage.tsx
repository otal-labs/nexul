// Mirrors internal/deploy/status_page.go's StatusPageView; the phone only reads it, as only the web has the form, though the server takes a phone session too (ADR 0309).
export type StatusState = "operational" | "degraded" | "down";

export interface StatusPageStack {
  stack_id: string;
  name: string;
}

export interface StatusPage {
  project_id: string;
  public: boolean;
  url?: string;
  title: string;
  stacks: StatusPageStack[];
  updated_at: string;
}

export interface StatusIncident {
  id: string;
  stack_id: string;
  name: string;
  state: StatusState;
  started_at: string;
  ended_at?: string;
  // The Owner's line when written is true, else the incident's default ("Outage", "Degraded performance").
  summary: string;
  written: boolean;
}

export interface StatusPageView {
  page: StatusPage | null;
  incidents: StatusIncident[];
}

const STATE_DOT: Record<StatusState, string> = { operational: "bg-success", degraded: "bg-warning-mark", down: "bg-destructive" };

// A resolved incident is history, so its dot goes quiet; an ongoing one keeps its state's hue.
export const incidentDot = (incident: StatusIncident): string => (incident.ended_at ? "bg-muted-foreground" : STATE_DOT[incident.state]);
