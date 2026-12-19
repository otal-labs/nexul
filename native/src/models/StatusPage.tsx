// Mirrors internal/deploy/status_page.go's StatusPageView; the phone only reads it, since changing the page is an Owner's act in the web app (ADR 0270).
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
// Before the instance has an address the server sends the path alone, which the phone reads against its own host.
export const statusPageAddress = (url: string, host: string | null | undefined): string => (url.startsWith("/") && host ? `${host}${url}` : url);

export const incidentDot = (incident: StatusIncident): string => (incident.ended_at ? "bg-muted-foreground" : STATE_DOT[incident.state]);
