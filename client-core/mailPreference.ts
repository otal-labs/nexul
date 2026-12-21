// Someone's missed-item mail, as GET /api/email/preference answers; mail_on says whether the instance sends mail at all.
export const MAIL_LEVELS = ["off", "mentions", "all"] as const;

export type MailLevel = (typeof MAIL_LEVELS)[number];

export const mailLevelLabels: Record<MailLevel, string> = {
  off: "Off",
  mentions: "Mentions only",
  all: "Everything",
};

export interface MailPreference {
  address: string;
  level: MailLevel;
  mail_on: boolean;
}
