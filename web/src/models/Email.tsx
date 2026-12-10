import { z } from "zod";

// The instance's mail as the email connector's readers see it; the password never comes back.
export interface EmailSettings {
  configured: boolean;
  enabled: boolean;
  host?: string;
  port?: string;
  username?: string;
  from?: string;
  password_set: boolean;
  // Why the last mail did not go, until one goes.
  last_error?: string;
  last_error_at?: string;
}

export const MAIL_LEVELS = ["off", "mentions", "all"] as const;

export type MailLevel = (typeof MAIL_LEVELS)[number];

export const mailLevelLabels: Record<MailLevel, string> = {
  off: "Off",
  mentions: "Mentions only",
  all: "Everything",
};

// Someone's missed-item mail; mail_on says whether the instance sends mail at all.
export interface MailPreference {
  address: string;
  level: MailLevel;
  mail_on: boolean;
}

export const MailAddressFormSchema = z.object({
  to: z.email("Enter an address such as alice@example.com"),
});

export type MailAddressFormData = z.infer<typeof MailAddressFormSchema>;
