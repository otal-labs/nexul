// A workspace's notification destinations as GET /api/workspaces/{id}/notification-destinations answers (ADR 0227).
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

export type DeliveryTone = "info" | "success" | "destructive" | "warning";

export const deliveryTone: Record<DeliveryStatus, DeliveryTone> = { pending: "info", sent: "success", failed: "destructive", skipped: "warning" };

// The word before a last send's age: "sent 3m ago", "failed 1h ago".
export const lastSendWord: Record<DeliveryStatus, string> = { pending: "sending since", sent: "sent", failed: "failed", skipped: "skipped" };

// What happened to one send, in a person's words: the receiver's answer, a retry still to come, or why it was not sent.
export const deliveryOutcome = (d: DestinationDelivery): string => {
  if (d.status === "sent") return `Sent, ${d.http_status}`;
  if (d.status === "pending" && d.attempts === 0) return "Queued";
  if (d.status === "pending") return `Retrying after ${d.attempts} tries: ${d.error ?? ""}`;
  if (d.status === "skipped") return `Not sent: ${d.error ?? ""}`;
  if (d.attempts > 1) return `Gave up after ${d.attempts} tries: ${d.error ?? ""}`;
  return `Failed: ${d.error ?? ""}`;
};

// What Send test answered: the receiver took it, or why not.
export const testOutcome = (sent: DestinationDelivery): string =>
  sent.status === "sent" ? "Test message sent" : `Test failed: ${sent.error ?? `answered ${sent.http_status}`}`;
