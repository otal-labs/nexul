import { z } from "zod";

export type IntegrationDeliveryStatus = "pending" | "delivered" | "failed" | "dead";

export interface Integration {
  id: string;
  name: string;
  webhook_url: string;
  scopes: string[];
  created_at: string;
  revoked_at?: string;
  // Set while the account that added it is disabled or removed: its token and its events are stopped.
  installer_inactive?: boolean;
  // The events it hears and its newest delivery, read with the list only.
  topics?: string[];
  // Those of its events its permissions don't cover, so it isn't sent them, with the permission each takes.
  unheard?: { topic: string; needs: string }[];
  last_delivery?: { topic: string; status: IntegrationDeliveryStatus; created_at: string; last_error?: string };
  // How many it was sent and never took, which can be sent again.
  failed_deliveries?: number;
}

// The token and the signing secret come with the answer that makes the integration, and never again.
export interface NewIntegration {
  install: Integration;
  token: string;
  webhook_secret: string;
}

const isWebhookURL = (raw: string) => {
  try {
    const u = new URL(raw);
    return ["http:", "https:"].includes(u.protocol) && u.username === "" && u.password === "";
  } catch {
    return false;
  }
};

export const IntegrationFormSchema = z.object({
  name: z.string().trim().min(1, "Name is required"),
  webhook_url: z.string().trim().refine((v) => v === "" || isWebhookURL(v), "An http or https address, with no user or password in it"),
  scopes: z.array(z.string()).min(1, "Pick at least one permission"),
});

export type IntegrationFormData = z.infer<typeof IntegrationFormSchema>;
