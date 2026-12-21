import { z } from "zod";

import { ALERT_EVENTS, DESTINATION_KINDS, type AlertEvent, type DestinationKind, type NotificationDestination } from "@nexul/client-core/notificationDestinations";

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

