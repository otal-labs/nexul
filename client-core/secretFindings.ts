// One repository's secret scan: off until an Owner turns it on; open counts only for who may see findings.
export interface SecretScan {
  project_id: string;
  owner: string;
  repo: string;
  enabled: boolean;
  scanned_commit?: string;
  scanned_at?: string;
  skipped: number;
  skip_reason?: string;
  open?: number;
}

export interface SecretDismissal {
  by_id: string;
  by_login: string;
  reason: string;
  at: string;
}

// A secret a push added: its kind and place and a masked line, never the value.
export interface SecretFinding {
  id: string;
  project_id: string;
  owner: string;
  repo: string;
  commit: string;
  path: string;
  line: number;
  kind: string;
  held: boolean;
  excerpt: string;
  advice: string;
  found_at: string;
  dismissed?: SecretDismissal;
}

const KIND_LABELS: Record<string, string> = {
  held_secret: "Secret this instance holds",
  nexul_token: "Nexul token",
  private_key: "Private key",
  bearer_token: "Bearer token",
  url_password: "Password in a URL",
  github_token: "GitHub token",
  gitlab_token: "GitLab token",
  aws_access_key: "AWS access key",
  slack_token: "Slack token",
  google_api_key: "Google API key",
  jwt: "JSON web token",
  stripe_key: "Stripe key",
  api_key: "API key",
  secret_variable: "Secret variable",
  secret_field: "Secret field",
};

export const secretKindLabel = (kind: string): string => KIND_LABELS[kind] ?? kind;

export const secretScanOf = (scans: readonly SecretScan[] | undefined, owner: string, repo: string): SecretScan | undefined =>
  scans?.find((s) => s.owner === owner && s.repo === repo);

// The server's cap on a dismissal's reason, so a phone or web form never sends one it refuses.
export const DISMISS_REASON_MAX = 500;
