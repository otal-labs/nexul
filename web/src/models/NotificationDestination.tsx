import { z } from "zod";

export const DESTINATION_KINDS = ["slack", "discord", "webhook"] as const;
export type DestinationKind = (typeof DESTINATION_KINDS)[number];

export const ALERT_EVENTS = ["deploy_failed", "service_down", "error_rate", "play_waiting"] as const;
export type AlertEvent = (typeof ALERT_EVENTS)[number];

export const destinationKindLabel: Record<DestinationKind, string> = {
  slack: "Slack",
  discord: "Discord",
  webhook: "Signed webhook",
};

export const alertEventLabel: Record<AlertEvent | "test", string> = {
  deploy_failed: "Deploy failed",
  service_down: "Service down",
  error_rate: "Error rate over its rule",
  play_waiting: "Play waiting on an answer",
  test: "Test",
};

export type DeliveryStatus = "pending" | "sent" | "failed" | "skipped";

// One send as a destination's log shows it: title is blank for one about something the reader can't open, and
// http_status is 0 when nothing came back.
export interface DestinationDelivery {
  id: string;
  destination_id: string;
  event: AlertEvent | "test";
  title: string;
  status: DeliveryStatus;
  attempts: number;
  http_status: number;
  error?: string;
  created_at: string;
}

// The URL and signing secret never come back; url_host tells destinations apart.
export interface NotificationDestination {
  id: string;
  workspace_id: string;
  name: string;
  kind: DestinationKind;
  url_host: string;
  events: AlertEvent[];
  project_id: string;
  enabled: boolean;
  owner_id: string;
  owner_name: string;
  // Sends given up in a row; three switch the destination off.
  failures: number;
  created_at: string;
  last_delivery?: DestinationDelivery;
  // Set once, on the create or rotate that made a webhook's signing secret.
  new_secret?: string;
}

export interface DestinationInput {
  name: string;
  kind: DestinationKind;
  url: string;
  events: AlertEvent[];
  project_id: string;
}

export interface DestinationPatch {
  name?: string;
  url?: string;
  events?: AlertEvent[];
  project_id?: string;
  enabled?: boolean;
  rotate_secret?: boolean;
}

const isDestinationURL = (raw: string) => {
  try {
    const u = new URL(raw);
    return u.protocol === "https:" && u.username === "" && u.password === "";
  } catch {
    return false;
  }
};

export const PROJECT_ALL = "all";

// An edit may leave the URL blank to keep the saved one, which the form never sees.
export const destinationFormSchema = (editing: boolean) =>
  z.object({
    name: z.string().trim().min(1, "Name it, such as #ops").max(80, "80 characters at most"),
    kind: z.enum(DESTINATION_KINDS),
    url: z
      .string()
      .trim()
      .refine((v) => (editing && v === "") || isDestinationURL(v), "An https address, with no user or password in it"),
    events: z.array(z.enum(ALERT_EVENTS)).min(1, "Pick at least one event"),
    project_id: z.string(),
  });

export type DestinationFormData = z.infer<ReturnType<typeof destinationFormSchema>>;

export const destinationFormValues = (d?: NotificationDestination): DestinationFormData => ({
  name: d?.name ?? "",
  kind: d?.kind ?? "slack",
  url: "",
  events: d?.events ?? ["deploy_failed", "service_down"],
  project_id: d?.project_id || PROJECT_ALL,
});

export const destinationInputOf = (data: DestinationFormData): DestinationInput => ({
  name: data.name,
  kind: data.kind,
  url: data.url,
  events: data.events,
  project_id: data.project_id === PROJECT_ALL ? "" : data.project_id,
});

// The patch an edit sends: a blank URL keeps the saved one.
export const destinationPatchOf = (data: DestinationFormData): DestinationPatch => {
  const { name, url, events, project_id } = destinationInputOf(data);
  return { name, events, project_id, ...(url !== "" && { url }) };
};

