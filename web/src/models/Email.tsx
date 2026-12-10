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
  // Mail to a project's address files tickets while this is on; the signing secret never comes back.
  inbound_enabled: boolean;
  inbound_address?: string;
  inbound_secret_set: boolean;
  // A reply to a mail about one ticket posts as a comment from its person's own address; off whenever inbound mail is.
  replies_enabled: boolean;
}

// A project's address, empty while it is off; inbound_on says an admin set up inbound mail at all.
export interface ProjectMailAddress {
  enabled: boolean;
  address?: string;
  inbound_on: boolean;
  // Mail a cap dropped in the hour since the first such drop.
  dropped_last_hour: number;
}

export const InboundMailFormSchema = z.object({
  address: z.email("Enter an address such as tickets@example.com"),
  // Empty keeps the secret already stored.
  secret: z.string().refine((s) => s === "" || s.length >= 32, "At least 32 characters, such as the output of openssl rand -hex 32"),
});

export type InboundMailFormData = z.infer<typeof InboundMailFormSchema>;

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
